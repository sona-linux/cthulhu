// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// Native selections can report their caret on a label/paragraph rather than
// its static text child. Transfer offsets only when both expose the identical
// text range. Captured hypertext parents own their direct-text offsets;
// embedded or ambiguous child offsets must never be guessed.
func (cursor *DocumentCursor) syncNativeCaret(ctx context.Context, reader DocumentCaretReader, focus atspi.ObjectID, offset int) error {
	if offset < 0 {
		return atspi.ErrNoDocumentCaret
	}
	if _, err := cursor.SyncFocus(ctx, focus); err != nil {
		return err
	}
	cursor.mu.Lock()
	defer cursor.mu.Unlock()
	place := &cursor.places[len(cursor.places)-1]
	doc, err := cursor.tree.DocumentView(ctx, place.focus)
	if err != nil {
		return err
	}
	node, offset, err := nativeCaretNode(ctx, reader, doc, focus, offset)
	if err != nil {
		return err
	}

	place.object, place.offset, place.origin = node.Reference, offset, CaretNavigation
	place.tableCell = atspi.ObjectID{}
	place.confirmPosition(doc)
	return nil
}

func nativeCaretNode(ctx context.Context, reader DocumentCaretReader, doc atspi.DocumentSnapshot, focus atspi.ObjectID, offset int) (atspi.DocumentNode, int, error) {
	node, _ := doc.Node(focus)
	if !node.Reference.Valid() || offset < 0 || offset > node.Snapshot.CharacterCount || node.Snapshot.Editable || node.Snapshot.Role == "password text" {
		return atspi.DocumentNode{}, 0, atspi.ErrNoDocumentCaret
	}
	for len(node.Children) != 0 && !wholeCaretNode(node.Snapshot) {
		if len(node.Snapshot.TextChildren) != 0 {
			embedded := atspi.ObjectID{}
			for _, child := range node.Snapshot.TextChildren {
				if child.Offset == offset {
					embedded = child.Child
					break
				}
			}
			if !embedded.Valid() {
				return node, offset, nil
			}
			child, ok := doc.Node(embedded)
			if !ok || child.Hidden || child.Snapshot.Editable || child.Snapshot.Role == "password text" {
				return atspi.DocumentNode{}, 0, atspi.ErrNoDocumentCaret
			}
			node, offset = child, 0
			continue
		}
		if len(node.Children) != 1 {
			return atspi.DocumentNode{}, 0, atspi.ErrNoDocumentCaret
		}
		child, ok := doc.Node(node.Children[0])
		if !ok || child.Hidden || child.Snapshot.Editable || child.Snapshot.CharacterCount != node.Snapshot.CharacterCount {
			return atspi.DocumentNode{}, 0, atspi.ErrNoDocumentCaret
		}
		probeOffset := max(0, min(offset, node.Snapshot.CharacterCount-1))
		parentText, err := reader.ReadDocumentCaret(ctx, node.Reference, probeOffset, atspi.DocumentCaretBrailleLine)
		if err != nil {
			return atspi.DocumentNode{}, 0, err
		}
		childText, err := reader.ReadDocumentCaret(ctx, child.Reference, probeOffset, atspi.DocumentCaretBrailleLine)
		if err != nil {
			return atspi.DocumentNode{}, 0, err
		}
		parentNative, childNative := documentBrailleNativeText(parentText), documentBrailleNativeText(childText)
		if parentText.Start != childText.Start || parentText.End != childText.End || parentNative == "" || parentNative != childNative {
			return atspi.DocumentNode{}, 0, atspi.ErrNoDocumentCaret
		}
		node = child
	}
	return node, offset, nil
}

// queuedCaret is a native caret waiting in the queue, guarded by queueMutex.
type queuedCaret struct {
	epoch  uint64
	focus  atspi.ObjectID
	offset int
}

// Use the navigation FIFO so a subsequent intercepted arrow sees the native
// selection endpoint, even if capturing the document is still in progress.
// Browsers can report many positions meanwhile, and only the newest matters.
// It replaces one still waiting, unless another request was queued after that.
func (worker *Worker) SyncDocumentCaret(focus atspi.ObjectID, offset int) error {
	if !focus.Valid() || offset < 0 {
		return atspi.ErrNoDocumentCaret
	}
	newest := queuedCaret{epoch: worker.documentEpoch.Load(), focus: focus, offset: offset}
	worker.queueMutex.Lock()
	if worker.queuedCaret != nil {
		*worker.queuedCaret = newest
		worker.queueMutex.Unlock()
		return nil
	}
	worker.queueMutex.Unlock()
	return worker.enqueue(request{nativeCaret: true, queuedCaret: &newest})
}

// keepQueuedCaret stops a newer position from replacing the one in the queue.
// Requests which wait for room in the queue call it first.
func (worker *Worker) keepQueuedCaret() {
	worker.queueMutex.Lock()
	worker.queuedCaret = nil
	worker.queueMutex.Unlock()
}

// takeNativeCaret fills in the newest position of a request leaving the queue.
func (worker *Worker) takeNativeCaret(taken *request) {
	if taken.queuedCaret == nil {
		return
	}
	worker.queueMutex.Lock()
	defer worker.queueMutex.Unlock()
	if worker.queuedCaret == taken.queuedCaret {
		worker.queuedCaret = nil
	}
	taken.documentEpoch, taken.nativeCaretFocus, taken.nativeCaretOffset =
		taken.queuedCaret.epoch, taken.queuedCaret.focus, taken.queuedCaret.offset
}

// captureForCaret captures the document under its own budget. Only a page
// load, tab switch or lost window ends it early: focus moving within the page
// does not, because the next command needs the same capture.
func (worker *Worker) captureForCaret(ctx context.Context, cursor *DocumentCursor, focus atspi.ObjectID, epoch uint64) (*DocumentCursor, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	worker.stateMutex.Lock()
	if worker.documentEpoch.Load() != epoch {
		worker.stateMutex.Unlock()
		return cursor, atspi.ErrStaleObject
	}
	worker.cancelCaretCapture = cancel
	worker.stateMutex.Unlock()
	defer func() {
		worker.stateMutex.Lock()
		worker.cancelCaretCapture = nil
		worker.stateMutex.Unlock()
	}()
	return worker.refreshDocumentCursor(ctx, cursor, focus)
}

// cancelCaretCaptureLocked ends the capture for a caret in a previous page or
// tab. The caller holds stateMutex.
func (worker *Worker) cancelCaretCaptureLocked() {
	if worker.cancelCaretCapture != nil {
		worker.cancelCaretCapture()
		worker.cancelCaretCapture = nil
	}
}

func (worker *Worker) syncDocumentCaret(ctx context.Context, cursor *DocumentCursor, request request) (Result, *DocumentCursor) {
	result := Result{DocumentNativeCaret: true, DocumentEpoch: request.documentEpoch, DocumentFocus: request.nativeCaretFocus}
	if worker.focus() != request.nativeCaretFocus {
		result.Err = atspi.ErrStaleObject
		return result, cursor
	}
	reader, ok := worker.nativeCapturerFor(request.nativeCaretFocus).(DocumentCaretReader)
	if !ok {
		result.Err = atspi.ErrNoDocumentCaret
		return result, cursor
	}
	place := func(cursor *DocumentCursor) error {
		readContext, cancel := context.WithTimeout(ctx, worker.captureTimeout)
		defer cancel()
		return cursor.syncNativeCaret(readContext, reader, request.nativeCaretFocus, request.nativeCaretOffset)
	}
	if cursor == nil {
		cursor, result.Err = worker.captureForCaret(ctx, nil, request.nativeCaretFocus, request.documentEpoch)
		if result.Err != nil {
			return result, cursor
		}
	}
	result.Err = place(cursor)
	if documentNeedsCapture(result.Err) {
		fresh, captureErr := worker.captureForCaret(ctx, cursor, request.nativeCaretFocus, request.documentEpoch)
		if captureErr == nil && worker.focus() == request.nativeCaretFocus {
			cursor = fresh
			result.Err = place(cursor)
		} else if captureErr != nil {
			result.Err = captureErr
		}
	}
	if result.Err == nil {
		result.DocumentPosition, result.Err = cursor.SyncFocus(ctx, request.nativeCaretFocus)
	}
	return result, cursor
}
