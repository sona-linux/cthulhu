// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version.
//
// This program is distributed in the hope that it will be useful, but WITHOUT
// ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for
// more details.
//
// You should have received a copy of the GNU General Public License along with
// this program. If not, see <https://www.gnu.org/licenses/gpl-3.0.html>.

package review

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
)

const (
	requestCapacity = 16
	resultCapacity  = 16
)

var ErrRequestQueueFull = errors.New("object review request queue is full")

// Worker owns the runtime review cursor and every potentially blocking tree
// capture. Focus updates are coalesced to the newest identity. Navigation
// requests remain ordered. After a document timeout, queued document commands
// are retired so an unavailable provider cannot build a backlog of failures.
type Worker struct {
	capturer               TreeCapturer
	captureTimeout         time.Duration
	flatCaptureTimeout     time.Duration
	documentCaptureTimeout time.Duration

	stateMutex     sync.Mutex
	latestFocus    atspi.ObjectID
	focusRevision  uint64
	tableFocus     atspi.ObjectID // guarded by stateMutex
	tableRevision  uint64
	focusChangedAt time.Time
	documentResets map[atspi.ObjectID]struct{}
	flatOrigin     atspi.ObjectID
	flatOffset     int
	started        bool
	cancel         context.CancelFunc
	done           chan struct{}

	wakeFocus       chan struct{}
	requests        chan request
	results         chan Result
	lineSequence    atomic.Uint64
	documentEpoch   atomic.Uint64
	documentBraille atomic.Bool

	// inputClock reports the input server timestamp of the newest key press
	// observed. It is set before Start and read when focus is handed off.
	inputClock func() input.Activity
	// lastCommandInput is the key press time of the newest stamped document
	// command. handoffInput is the newest key press time that preceded a
	// focus handoff the reader treats as real; a command stamped with an
	// older time belongs to the previous owner. Zero means none.
	lastCommandInput atomic.Uint32
	handoffInput     atomic.Uint32
	// speculative is the warm-up capture in flight, guarded by stateMutex.
	speculative *speculativeCapture
	// lastDocumentDemand records the last successfully queued interactive
	// document request in the current generation, guarded by stateMutex.
	lastDocumentDemand time.Time
	// documentReplacementWait bounds a command whose document root died while
	// it waits for the browser to report the replacement document.
	documentReplacementWait time.Duration
	// speculativeCutoff bounds a warm-up capture no command is waiting for.
	speculativeCutoff time.Duration
	// cancelCaretCapture ends the capture for a native caret, guarded by
	// stateMutex. Nil when none is running.
	cancelCaretCapture context.CancelFunc

	// queuedCaret is the native caret at the end of the queue, so a newer
	// position can replace it there. queueMutex can be taken with stateMutex
	// held, never the other way around.
	queueMutex  sync.Mutex
	queuedCaret *queuedCaret

	// Retained browse cursors per captured document tree, so returning to
	// a tab resumes its place instead of restarting cold. Owned by the
	// run goroutine (document moves run there); no lock.
	documentCursors     map[*atspi.AccessibleTree]*DocumentCursor
	documentCursorOrder []*atspi.AccessibleTree
	documentBookmarks   []documentBookmark
	// activeCommandInput is the input stamp of the document command the run
	// goroutine is executing, zero for unstamped work. Owned by run.
	activeCommandInput uint32
}

// ErrSuperseded reports a document command retired because its owner changed
// before it completed: the page it targeted was replaced, or the user moved
// focus with later input. Its result must not be presented.
var ErrSuperseded = errors.New("document command superseded by a newer owner")

// SetDocumentBrailleEnabled avoids extra native line reads while braille is off.
func (worker *Worker) SetDocumentBrailleEnabled(enabled bool) {
	worker.documentBraille.Store(enabled)
}

// ResetDocument retires queued work and saved positions in the document that
// loaded. Focus can remain in browser chrome.
func (worker *Worker) ResetDocument(document, focus atspi.ObjectID) {
	worker.resetDocument(focus, document)
}

// SuspendDocument retires queued work for the previously selected tab
// without retiring its browse cursors, so returning to the tab (or its
// workspace) resumes each document's place. Only for focus/tab switches
// where no page (re)loaded.
func (worker *Worker) SuspendDocument(focus atspi.ObjectID) {
	worker.resetDocument(focus, atspi.ObjectID{})
}

func (worker *Worker) resetDocument(focus, document atspi.ObjectID) {
	worker.stateMutex.Lock()
	worker.latestFocus = focus
	worker.focusRevision++
	worker.focusChangedAt = time.Now()
	worker.flatOrigin = atspi.ObjectID{}
	worker.documentEpoch.Add(1)
	worker.lastDocumentDemand = time.Time{}
	worker.cancelSpeculativeLocked()
	worker.cancelCaretCaptureLocked()
	if document.Valid() {
		if worker.documentResets == nil {
			worker.documentResets = make(map[atspi.ObjectID]struct{})
		}
		worker.documentResets[document] = struct{}{}
	}
	worker.stateMutex.Unlock()
	select {
	case worker.wakeFocus <- struct{}{}:
	default:
	}
}

// CurrentDocumentResult reports whether a result still belongs to the current
// document generation and, for a command stamped with its input, whether no
// focus handoff caused by later input has superseded it.
func (worker *Worker) CurrentDocumentResult(result Result) bool {
	return result.DocumentEpoch == worker.documentEpoch.Load() && !worker.commandSuperseded(result.commandInput)
}

// CommandInput identifies the key press that issued a document command by
// its input server timestamp, as delivered with the command. The zero value
// issues an unstamped command, which no focus handoff retires; touch
// gestures and other synthetic commands use it.
type CommandInput struct{ Time uint32 }

// SetInputClock supplies observed key press timestamps in the same time base
// as command timestamps. Call it before Start. Without it no stamped
// command is retired based on a newer key press.
func (worker *Worker) SetInputClock(clock func() input.Activity) error {
	worker.stateMutex.Lock()
	defer worker.stateMutex.Unlock()
	if worker.started {
		return errors.New("cannot change input clock after start")
	}
	worker.inputClock = clock
	return nil
}

// inputBefore orders two input server timestamps across wraparound. Unknown
// times have no order.
func inputBefore(earlier, later uint32) bool {
	return earlier != 0 && later != 0 && int32(earlier-later) < 0
}

// stampCommand records the newest document command's key press time.
func (worker *Worker) stampCommand(input CommandInput) uint32 {
	for {
		last := worker.lastCommandInput.Load()
		if input.Time == 0 || last != 0 && !inputBefore(last, input.Time) ||
			worker.lastCommandInput.CompareAndSwap(last, input.Time) {
			return input.Time
		}
	}
}

// commandSuperseded reports a stamped command issued before the key press
// behind the newest focus handoff.
func (worker *Worker) commandSuperseded(input uint32) bool {
	return inputBefore(input, worker.handoffInput.Load())
}

func (worker *Worker) DocumentEpoch() uint64 { return worker.documentEpoch.Load() }

func NewWorker(capturer TreeCapturer, captureTimeout time.Duration) (*Worker, error) {
	if capturer == nil {
		return nil, errors.New("create object review worker: nil tree capturer")
	}
	if captureTimeout <= 0 {
		return nil, errors.New("create object review worker: capture timeout must be positive")
	}
	return &Worker{
		capturer:                capturer,
		captureTimeout:          captureTimeout,
		flatCaptureTimeout:      captureTimeout,
		documentCaptureTimeout:  captureTimeout,
		documentReplacementWait: defaultDocumentReplacementWait,
		speculativeCutoff:       defaultSpeculativeCaptureCutoff,
		wakeFocus:               make(chan struct{}, 1),
		requests:                make(chan request, requestCapacity),
		results:                 make(chan Result, resultCapacity),
	}, nil
}

// SetFlatCaptureTimeout gives viewport review its own capture budget. Call it
// before Start; ordinary object and document operations keep their deadline.
func (worker *Worker) SetFlatCaptureTimeout(timeout time.Duration) error {
	if timeout <= 0 {
		return errors.New("flat review capture timeout must be positive")
	}
	worker.stateMutex.Lock()
	defer worker.stateMutex.Unlock()
	if worker.started {
		return errors.New("cannot change flat review capture timeout after start")
	}
	worker.flatCaptureTimeout = timeout
	return nil
}

// SetDocumentCaptureTimeout gives whole-document capture its own budget.
// Call before Start; native text, placement, and activation keep their short deadline.
func (worker *Worker) SetDocumentCaptureTimeout(timeout time.Duration) error {
	if timeout <= 0 {
		return errors.New("document capture timeout must be positive")
	}
	worker.stateMutex.Lock()
	defer worker.stateMutex.Unlock()
	if worker.started {
		return errors.New("cannot change document capture timeout after start")
	}
	worker.documentCaptureTimeout = timeout
	return nil
}

func (worker *Worker) Results() <-chan Result {
	return worker.results
}

func (worker *Worker) Start(ctx context.Context) error {
	if ctx == nil {
		return errors.New("start object review worker: nil context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	worker.stateMutex.Lock()
	defer worker.stateMutex.Unlock()
	if worker.started {
		return errors.New("object review worker already started")
	}
	workerContext, cancel := context.WithCancel(ctx)
	worker.started = true
	worker.cancel = cancel
	worker.done = make(chan struct{})
	go worker.run(workerContext, worker.done)
	return nil
}

func (worker *Worker) Stop(ctx context.Context) error {
	if ctx == nil {
		return errors.New("stop object review worker: nil context")
	}
	worker.stateMutex.Lock()
	cancel, done := worker.cancel, worker.done
	worker.stateMutex.Unlock()
	if done == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SyncFocus records the newest focused identity without waiting for capture.
// Invalid identities are ignored because some synthetic or shutdown events do
// not identify a live AT-SPI object.
func (worker *Worker) SyncFocus(focus atspi.ObjectID) {
	if !focus.Valid() {
		return
	}
	worker.stateMutex.Lock()
	if worker.latestFocus != focus {
		worker.focusRevision++
		worker.focusChangedAt = time.Now()
		worker.flatOrigin = atspi.ObjectID{}
	}
	worker.latestFocus = focus
	worker.stateMutex.Unlock()
	select {
	case worker.wakeFocus <- struct{}{}:
	default:
	}
}

// HandOffFocus records a native focus change the reader presents as real,
// such as Tab, a click, or a page moving focus into a dialog. Like SyncFocus
// it follows the newest identity. In addition, document commands issued
// before the input that caused the change are retired, so a late result can
// neither override the new focus nor act on a control the user left, even if
// focus has since returned to it. A change observed while the newest input
// is itself a queued reader command is attributed to earlier input or to the
// page, so it keeps that command, as SyncFocus does. Placement echoes and
// caret following use SyncFocus.
func (worker *Worker) HandOffFocus(focus atspi.ObjectID) {
	if !focus.Valid() {
		return
	}
	worker.stateMutex.Lock()
	if worker.latestFocus != focus {
		worker.focusRevision++
		worker.focusChangedAt = time.Now()
		worker.flatOrigin = atspi.ObjectID{}
		worker.cancelSpeculativeLocked()
		// The newest key press the input listener has seen preceded this
		// focus. If it issued the newest command, the focus came from earlier
		// input or from the page. A listener that lags the command delivery
		// reports an older press, which retires only older commands.
		if worker.inputClock != nil {
			activity := worker.inputClock()
			latest := activity.LastPress
			if latest == worker.lastCommandInput.Load() {
				// A subsequent reader key can reach both listeners before
				// Tab's focus event. Preserve the earlier traversal boundary.
				latest = activity.LastTabPress
			}
			if latest != 0 && latest != worker.lastCommandInput.Load() {
				if handoff := worker.handoffInput.Load(); handoff == 0 || inputBefore(handoff, latest) {
					worker.handoffInput.Store(latest)
				}
			}
		}
	}
	worker.latestFocus = focus
	worker.stateMutex.Unlock()
	select {
	case worker.wakeFocus <- struct{}{}:
	default:
	}
}

// documentOwner identifies the document generation and focus a command
// started under. Any change means the browser reported a different owner.
type documentOwner struct {
	epoch          uint64
	focusChangedAt time.Time
}

func (worker *Worker) currentDocumentOwner() documentOwner {
	worker.stateMutex.Lock()
	defer worker.stateMutex.Unlock()
	return documentOwner{epoch: worker.documentEpoch.Load(), focusChangedAt: worker.focusChangedAt}
}

// Recover a removed browse cursor only while it is still the current focus.
func (worker *Worker) recoverDocumentFocus(oldFocus, newFocus atspi.ObjectID, epoch uint64) bool {
	worker.stateMutex.Lock()
	defer worker.stateMutex.Unlock()
	if worker.latestFocus != oldFocus || worker.documentEpoch.Load() != epoch || worker.commandSuperseded(worker.activeCommandInput) {
		return false
	}
	worker.latestFocus = newFocus
	worker.focusRevision++
	// This is a rebind inside the captured document. Only browser-reported
	// focus changes can end a wait for a replacement page.
	return true
}

// ClearFocus retires review ownership when the active window is deactivated
// or destroyed. Unlike SyncFocus, an invalid identity is meaningful here.
func (worker *Worker) ClearFocus() {
	worker.stateMutex.Lock()
	worker.latestFocus = atspi.ObjectID{}
	worker.focusRevision++
	worker.focusChangedAt = time.Now()
	worker.flatOrigin = atspi.ObjectID{}
	worker.documentEpoch.Add(1)
	worker.lastDocumentDemand = time.Time{}
	worker.cancelSpeculativeLocked()
	worker.cancelCaretCaptureLocked()
	worker.stateMutex.Unlock()
	select {
	case worker.wakeFocus <- struct{}{}:
	default:
	}
}

// enqueue adds a request without waiting for room.
func (worker *Worker) enqueue(queued request) error {
	worker.queueMutex.Lock()
	defer worker.queueMutex.Unlock()
	select {
	case worker.requests <- queued:
		worker.queuedCaret = queued.queuedCaret
		return nil
	default:
		return ErrRequestQueueFull
	}
}

// Move queues a semantic navigation request without waiting for AT-SPI.
func (worker *Worker) Move(direction Direction) error {
	if direction < Parent || direction > PreviousItem {
		return fmt.Errorf("%w: %d", ErrInvalidDirection, direction)
	}
	return worker.enqueue(request{direction: direction})
}

func (worker *Worker) run(ctx context.Context, done chan<- struct{}) {
	defer close(done)
	var cursor *Cursor
	var document *DocumentCursor
	var documentTextTree *atspi.AccessibleTree
	var documentEpoch uint64
	var failedDocumentBefore time.Time
	var interestFocus atspi.ObjectID
	var interestRevision uint64
	explicitInterest := implicitInterest
	var tableCell atspi.ObjectID // The cell behind tableInterest.
	flat := &FlatCursor{}
	var flatTree *atspi.AccessibleTree
	// held is the first non-identical request found while coalescing
	// queued identical document moves; it runs next, in order.
	var held *request
	takeRepeat := func(first request) int {
		repeat := 1
		for {
			select {
			case next := <-worker.requests:
				if sameDocumentRepeat(first, next) && !worker.documentRepeatCrossesHandoff(first, next) {
					repeat++
					continue
				}
				held = &next
				return repeat
			default:
				return repeat
			}
		}
	}
	for {
		// A ready request/result channel can win a select even after Stop.
		// Do not drain queued work or start further captures during shutdown.
		if ctx.Err() != nil {
			return
		}
		var request request
		if held != nil {
			request, held = *held, nil
		} else {
			select {
			case <-ctx.Done():
				return
			case <-worker.wakeFocus:
				if next, err := worker.syncLatestFocus(ctx, cursor, false); err == nil {
					cursor = next
				}
				continue
			case request = <-worker.requests:
			}
		}
		worker.takeNativeCaret(&request)
		{
			worker.stateMutex.Lock()
			focus, revision := worker.latestFocus, worker.focusRevision
			epoch, resets := worker.documentEpoch.Load(), worker.documentResets
			worker.documentResets = nil
			worker.stateMutex.Unlock()
			if revision != interestRevision || focus != interestFocus {
				interestFocus, interestRevision, explicitInterest = focus, revision, implicitInterest
			}
			if epoch != documentEpoch {
				for id := range resets {
					worker.retireDocumentCursor(id)
				}
				document, documentTextTree = nil, nil
				explicitInterest = implicitInterest
				flat, flatTree = &FlatCursor{}, nil
				documentEpoch = epoch
				failedDocumentBefore = time.Time{}
			}
			if request.documentList != nil {
				list, err := worker.listDocument(ctx, document, request.documentList)
				request.documentList.result <- documentListReply{list, err}
				continue
			}
			if request.windowText != nil {
				var text WindowText
				var err error
				text, flatTree, err = worker.readWindowText(ctx, flat, flatTree, request.windowText)
				request.windowText.result <- windowTextReply{text, err}
				continue
			}
			if request.warmDocumentFocus.Valid() {
				if request.documentEpoch == documentEpoch && request.warmDocumentFocus == focus {
					document = worker.warmDocument(ctx, document, focus, documentEpoch, request.queuedAt)
				}
				continue
			}
			if request.interest != nil {
				if request.interest.pinned && request.interest.focusRevision != interestRevision {
					request.interest.result <- interestReply{err: ErrNoCurrent}
					continue
				}
				interest, err := Interest{Object: tableCell, Offset: -1}, request.interest.ctx.Err()
				if explicitInterest != tableInterest {
					interest, err = resolveInterest(request.interest.ctx, interestFocus, explicitInterest, cursor, flat, flatTree, document)
				}
				interest.Focus = interestFocus
				worker.stateMutex.Lock()
				currentFocus, currentRevision := worker.latestFocus, worker.focusRevision
				worker.stateMutex.Unlock()
				if currentFocus != interestFocus || currentRevision != interestRevision {
					interest, err = Interest{}, ErrNoCurrent
				}
				if contextErr := request.interest.ctx.Err(); contextErr != nil {
					interest, err = Interest{}, contextErr
				}
				request.interest.result <- interestReply{interest, err}
				continue
			}
			if request.reviewObject.Valid() {
				if next, ok := worker.reviewObject(ctx, cursor, request.reviewObject); ok {
					cursor = next
					explicitInterest = objectInterest
					worker.stateMutex.Lock()
					interestFocus, interestRevision = worker.latestFocus, worker.focusRevision
					worker.stateMutex.Unlock()
				} else if next != nil {
					cursor = next
				}
				continue
			}
			if (request.whereAmI || request.currentLine || request.brailleRoute != nil || request.nativeCaret || request.readAll != nil || request.readAllNext != nil || request.line || request.listSelection != nil || request.target != 0 || request.caretCommand != 0 || request.activate || request.fragment != "" || request.unit != 0) && request.documentEpoch != documentEpoch {
				if request.brailleRoute != nil {
					request.brailleRoute.done <- atspi.ErrStaleObject
				}
				continue
			}
			if worker.commandSuperseded(request.inputTime) {
				// Focus was handed off by input after this command. Its owner
				// is gone even if the same object regained focus since.
				continue
			}
			documentCommand := request.listSelection != nil || request.target != 0 || request.caretCommand != 0 || request.activate || request.fragment != ""
			if documentCommand && request.queuedAt.Before(failedDocumentBefore) {
				continue
			}
			worker.activeCommandInput = request.inputTime
			var result Result
			if request.table != 0 {
				result = worker.readTable(ctx, request)
			} else if request.whereAmI {
				result = worker.readWhereAmI(ctx, request)
			} else if request.currentLine {
				result = worker.readCurrentLine(ctx, document, request.currentLineBrowse)
				result.FlatSpeech = request.flatSpeech
			} else if request.listSelection != nil {
				result, document = worker.selectDocumentList(ctx, document, request.listSelection)
			} else if request.brailleRoute != nil {
				result = worker.routeDocumentBraille(ctx, document, request)
			} else if request.nativeCaret {
				result, document = worker.syncDocumentCaret(ctx, document, request)
			} else if request.readPosition != nil {
				if request.documentEpoch != documentEpoch || request.readFocus != worker.focus() {
					continue
				}
				var followed bool
				document, followed = worker.followReadAll(ctx, document, request)
				if !followed {
					continue
				}
				result = Result{ReadAllPosition: true, ReadAllContext: request.readContext, DocumentFocus: request.readFocus, DocumentPosition: *request.readPosition}
			} else if request.readAll != nil || request.readAllNext != nil {
				readAllContext := request.readAll
				if request.readAllNext != nil {
					readAllContext = request.readAllNext.ctx
					if readAllContext.Err() != nil {
						continue
					}
				}
				readContext, cancel := context.WithCancel(ctx)
				stop := context.AfterFunc(readAllContext, cancel)
				if request.readAllNext != nil {
					result = worker.readAllBatch(readContext, request.readAllNext)
					result.ReadAllContinued = true
				} else {
					result = worker.readAll(readContext, readAllContext, document)
				}
				stop()
				cancel()
				result.ReadAllContext = readAllContext
				worker.continueReadAll(readAllContext, &result)
			} else if request.line {
				result, documentTextTree = worker.readDocumentLine(ctx, documentTextTree, request.lineRequest, request.lineFocus, request.lineOffset)
				result.Elapsed = time.Since(request.queuedAt)
			} else if request.target != 0 {
				result, document = worker.moveDocumentRepeated(ctx, document, request.target, request.level, request.backwards, request.documentEpoch, takeRepeat(request))
				result.Elapsed = time.Since(request.queuedAt)
			} else if request.caretCommand != 0 {
				result, document = worker.moveDocumentCaret(ctx, document, request.caretCommand, request.documentEpoch)
				result.Elapsed = time.Since(request.queuedAt)
			} else if request.activate {
				result, document = worker.activateDocumentCaret(ctx, document, request.documentEpoch)
				result.Elapsed = time.Since(request.queuedAt)
			} else if request.fragment != "" {
				result, document = worker.jumpDocumentFragment(ctx, document, request.fragment, request.documentEpoch)
				result.Elapsed = time.Since(request.queuedAt)
			} else if request.unit != 0 {
				result, flatTree = worker.readFlat(ctx, flat, flatTree, request.unit, request.step)
				result.FlatSpeech = request.flatSpeech
			} else {
				movement := worker.move(ctx, cursor, request.direction)
				cursor = movement.cursor
				result = movement.Result
			}
			if result.Err == nil {
				if request.table != 0 {
					if result.Table.Moved {
						explicitInterest, tableCell = tableInterest, result.Table.Cell.ID()
					}
				} else if request.unit != 0 {
					explicitInterest = flatInterest
				} else if request.direction != 0 {
					explicitInterest = objectInterest
				} else if request.brailleRoute != nil || request.listSelection != nil || request.target != 0 || request.caretCommand != 0 || request.nativeCaret || request.fragment != "" || request.readPosition != nil {
					explicitInterest = implicitInterest
				}
				worker.stateMutex.Lock()
				if worker.latestFocus != interestFocus || worker.focusRevision != interestRevision {
					explicitInterest = implicitInterest
				}
				interestFocus, interestRevision = worker.latestFocus, worker.focusRevision
				worker.stateMutex.Unlock()
			}
			worker.activeCommandInput = 0
			result.DocumentEpoch = request.documentEpoch
			result.commandInput = request.inputTime
			if result.Err == nil && worker.CurrentDocumentResult(result) && result.DocumentFocus == worker.focus() &&
				(result.Moved || result.ReadAllPosition || result.DocumentNativeCaret) {
				worker.rememberDocumentBookmark(ctx, document, result.DocumentPosition)
			}
			if documentCommand && result.retiredBefore.After(failedDocumentBefore) {
				// Commands queued against the retired root must never fall
				// through to its replacement, even without a load event.
				failedDocumentBefore = result.retiredBefore
			}
			if documentCommand && worker.CurrentDocumentResult(result) &&
				(errors.Is(result.Err, context.DeadlineExceeded) || errors.Is(result.Err, atspi.ErrProviderHung)) {
				// Keys pressed while the provider was unavailable must not each
				// start another full timeout. A command issued after this failure
				// can try again; successful navigation keeps its ordered steps.
				failedDocumentBefore = time.Now()
			}
			if request.brailleRoute != nil || request.listSelection != nil || request.target != 0 || request.caretCommand != 0 || request.fragment != "" {
				result = worker.readDocumentBraille(ctx, result)
				result.Elapsed = time.Since(request.queuedAt)
			}
			select {
			case worker.results <- result:
			case <-ctx.Done():
				return
			}
		}
	}
}

func (worker *Worker) focus() atspi.ObjectID {
	worker.stateMutex.Lock()
	defer worker.stateMutex.Unlock()
	return worker.latestFocus
}

func (worker *Worker) Focus() atspi.ObjectID { return worker.focus() }
