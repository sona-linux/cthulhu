// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"slices"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// defaultDocumentReplacementWait bounds how long a command whose document root
// died waits for the browser to report a replacement before it fails. Brave
// has been observed to focus the new document 15 ms after the old root died,
// and 340 ms after it during a challenge page's redirect. Over a day of
// browsing, a page's title change preceded focus on its new document by more
// than 100 ms in 13 of 43 navigations and by more than 500 ms in 2. The wait
// ends as soon as the owner changes. Successful commands never wait.
const defaultDocumentReplacementWait = 500 * time.Millisecond

// defaultSpeculativeCaptureCutoff bounds a warm-up capture nobody is waiting
// for, so a slow provider cannot keep the worker busy before any key arrives.
const defaultSpeculativeCaptureCutoff = 3 * time.Second

var (
	errSpeculativeExpired    = errors.New("speculative document capture expired")
	errSpeculativeSuperseded = errors.New("speculative document capture superseded")
)

// speculativeCapture is a warm-up capture in flight. Its cutoff cancels the
// capture instead of setting a deadline, so the adapter never marks a healthy
// but slow provider as hung because of work no user requested. A document
// command for the same generation removes the cutoff: the command needs the
// same capture, and is queued behind it, so it reuses the work already done
// under the ordinary interactive deadline.
type speculativeCapture struct {
	epoch  uint64
	cancel context.CancelCauseFunc
	cutoff *time.Timer
}

// beginSpeculative returns the context for one warm-up capture and the
// function that ends it. A generation change cancels the capture.
func (worker *Worker) beginSpeculative(ctx context.Context, focus atspi.ObjectID, epoch uint64, queuedAt time.Time) (context.Context, func()) {
	speculativeContext, cancel := context.WithCancelCause(ctx)
	worker.stateMutex.Lock()
	if worker.documentEpoch.Load() != epoch || worker.latestFocus != focus {
		worker.stateMutex.Unlock()
		cancel(errSpeculativeSuperseded)
		return speculativeContext, func() {}
	}
	cutoff := worker.speculativeCutoff
	if cutoff <= 0 {
		cutoff = defaultSpeculativeCaptureCutoff
	}
	capture := &speculativeCapture{epoch: epoch, cancel: cancel}
	if !worker.lastDocumentDemand.After(queuedAt) {
		capture.cutoff = time.AfterFunc(cutoff, func() { cancel(errSpeculativeExpired) })
	}
	worker.cancelSpeculativeLocked()
	worker.speculative = capture
	worker.stateMutex.Unlock()
	return speculativeContext, func() {
		worker.stateMutex.Lock()
		if worker.speculative == capture {
			worker.speculative = nil
		}
		worker.stateMutex.Unlock()
		if capture.cutoff != nil {
			capture.cutoff.Stop()
		}
		cancel(nil)
	}
}

// demandDocument tells an in-flight warm-up that a document command for the
// same generation is waiting for it.
func (worker *Worker) demandDocumentLocked(epoch uint64) {
	if capture := worker.speculative; capture != nil && capture.epoch == epoch && capture.cutoff != nil {
		capture.cutoff.Stop()
	}
}

// cancelSpeculativeLocked retires warm-up work for a previous generation.
// The caller holds stateMutex.
func (worker *Worker) cancelSpeculativeLocked() {
	if capture := worker.speculative; capture != nil {
		if capture.cutoff != nil {
			capture.cutoff.Stop()
		}
		capture.cancel(errSpeculativeSuperseded)
		worker.speculative = nil
	}
}

// awaitDocumentReplacement parks a command whose document root died before
// the browser reported what replaced it. It reports true when the owner
// changed meanwhile: another focus, a load or a tab switch. The command is
// then superseded. It must never run on the new page, which presents itself
// through its own focus and load events. Without a change within the bound,
// the command's original failure stands and is presented once.
func (worker *Worker) awaitDocumentReplacement(ctx context.Context, owner documentOwner) bool {
	if worker.currentDocumentOwner() != owner {
		return true
	}
	if worker.documentReplacementWait <= 0 {
		return false
	}
	timer := time.NewTimer(worker.documentReplacementWait)
	defer timer.Stop()
	woke := false
	defer func() {
		// The run loop syncs object review on the same signal.
		if woke {
			select {
			case worker.wakeFocus <- struct{}{}:
			default:
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			return worker.currentDocumentOwner() != owner
		case <-worker.wakeFocus:
			woke = true
			if worker.currentDocumentOwner() != owner {
				return true
			}
		}
	}
}

// documentCaptureFailure classifies a failed movement capture. When the
// document root itself died, the command waits briefly for the browser to
// report the replacement. If one arrives, the command is superseded and
// silently retired instead of reporting a lost location on the new page.
func (worker *Worker) documentCaptureFailure(ctx context.Context, result *Result, err error, owner documentOwner) error {
	if !errors.Is(err, atspi.ErrDocumentRetired) {
		return err
	}
	result.Moved = false
	if worker.awaitDocumentReplacement(ctx, owner) {
		result.DocumentDiagnostics.Outcome = outcomeReplaced
		result.retiredBefore = worker.currentDocumentOwner().focusChangedAt
		return ErrSuperseded
	}
	result.DocumentDiagnostics.Outcome = outcomeRetired
	result.retiredBefore = time.Now()
	return err
}

// adoptFocusAfterCapture keeps a command on the owner it was issued for after
// a capture. Focus that moved during the capture is followed only when the
// captured document contains it; focus elsewhere means the page or the user
// moved on, and the command must not run there.
func (worker *Worker) adoptFocusAfterCapture(tree *atspi.AccessibleTree, result *Result) bool {
	if !worker.CurrentDocumentResult(*result) {
		return false
	}
	focus := worker.focus()
	if focus == result.DocumentFocus {
		return true
	}
	if tree == nil || !focus.Valid() {
		return false
	}
	if _, err := tree.Reference(focus); err != nil {
		return false
	}
	result.DocumentFocus = focus
	return true
}

// A native text read can finish after a real focus handoff or pointer press.
// Keep the saved virtual location if the command was retired during that
// read. Cached text ranges are tied to the tree and can still be reused.
type documentCursorPosition struct {
	places   []documentPlace
	bookmark documentBookmark
	active   atspi.ObjectReference
}

type documentMovement map[*DocumentCursor]documentCursorPosition

func (movement documentMovement) remember(cursor *DocumentCursor) {
	if _, saved := movement[cursor]; saved {
		return
	}
	cursor.mu.Lock()
	movement[cursor] = documentCursorPosition{
		places: slices.Clone(cursor.places), bookmark: cursor.bookmark, active: cursor.active,
	}
	cursor.mu.Unlock()
}

func (movement documentMovement) rollbackIfSuperseded(worker *Worker, result *Result) {
	if worker.CurrentDocumentResult(*result) && !errors.Is(result.Err, ErrSuperseded) {
		return
	}
	for cursor, saved := range movement {
		cursor.mu.Lock()
		cursor.places, cursor.bookmark, cursor.active = saved.places, saved.bookmark, saved.active
		cursor.mu.Unlock()
	}
	result.Err, result.Moved = ErrSuperseded, false
	if result.DocumentDiagnostics.Outcome == "" {
		result.DocumentDiagnostics.Outcome = outcomeOwnerChanged
	}
}
