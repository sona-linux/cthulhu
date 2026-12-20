// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
)

// turnoverCapturer serves one programmed outcome per capture focus and
// records native placements, so a test can kill a document between commands.
type turnoverCapturer struct {
	caretTextReader
	mu         sync.Mutex
	trees      map[atspi.ObjectID]*atspi.AccessibleTree
	errs       map[atspi.ObjectID]error
	captures   []atspi.ObjectID
	placements []atspi.ObjectID
	captured   chan atspi.ObjectID
	// block, when set, holds every capture until it is closed or the
	// capture context ends, and reports the context it ended with.
	block      chan struct{}
	blockedErr chan error
	// refresh runs once before the next capture of its focus, as the
	// adapter refreshes a retained tree in place.
	refresh map[atspi.ObjectID]func()
}

func newTurnoverCapturer(text caretTextReader) *turnoverCapturer {
	return &turnoverCapturer{caretTextReader: text, trees: map[atspi.ObjectID]*atspi.AccessibleTree{},
		errs: map[atspi.ObjectID]error{}, captured: make(chan atspi.ObjectID, 16), blockedErr: make(chan error, 4),
		refresh: map[atspi.ObjectID]func(){}}
}

func (capturer *turnoverCapturer) set(focus atspi.ObjectID, tree *atspi.AccessibleTree, err error) {
	capturer.mu.Lock()
	defer capturer.mu.Unlock()
	capturer.trees[focus], capturer.errs[focus] = tree, err
}

func (capturer *turnoverCapturer) CaptureDocument(ctx context.Context, focus atspi.ObjectID) (*atspi.AccessibleTree, error) {
	capturer.mu.Lock()
	capturer.captures = append(capturer.captures, focus)
	tree, err, block := capturer.trees[focus], capturer.errs[focus], capturer.block
	refresh := capturer.refresh[focus]
	delete(capturer.refresh, focus)
	capturer.mu.Unlock()
	if refresh != nil {
		refresh()
	}
	capturer.captured <- focus
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			capturer.blockedErr <- ctx.Err()
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	if tree == nil {
		return nil, fmt.Errorf("%w: bus %q path %q", atspi.ErrObjectNotFound, focus.BusName, focus.Path)
	}
	return tree, nil
}

func (capturer *turnoverCapturer) CaptureDocumentText(ctx context.Context, focus atspi.ObjectID) (*atspi.AccessibleTree, error) {
	return capturer.CaptureDocument(ctx, focus)
}

func (capturer *turnoverCapturer) CaptureReviewWindow(ctx context.Context, focus atspi.ObjectID) (*atspi.AccessibleTree, error) {
	return capturer.CaptureDocument(ctx, focus)
}

func (capturer *turnoverCapturer) CaptureDesktop(context.Context) (*atspi.AccessibleTree, error) {
	return nil, atspi.ErrObjectNotFound
}

func (capturer *turnoverCapturer) SetDocumentCaretPosition(_ context.Context, position atspi.ObjectReference, _ atspi.ObjectID, _ int) error {
	capturer.mu.Lock()
	defer capturer.mu.Unlock()
	capturer.placements = append(capturer.placements, position.ID())
	return nil
}

func (capturer *turnoverCapturer) SetDocumentPosition(_ context.Context, position atspi.ObjectReference, _ atspi.ObjectID) error {
	capturer.mu.Lock()
	defer capturer.mu.Unlock()
	capturer.placements = append(capturer.placements, position.ID())
	return nil
}

// refreshInPlace replaces the retained tree's content at the next capture.
func (capturer *turnoverCapturer) refreshInPlace(t *testing.T, focus atspi.ObjectID, tree *atspi.AccessibleTree, root atspi.ObjectID, nodes []atspi.TreeNode) {
	capturer.mu.Lock()
	defer capturer.mu.Unlock()
	capturer.refresh[focus] = func() {
		if err := tree.Replace(root, nodes); err != nil {
			t.Error(err)
		}
	}
}

func (capturer *turnoverCapturer) placementCount() int {
	capturer.mu.Lock()
	defer capturer.mu.Unlock()
	return len(capturer.placements)
}

func (capturer *turnoverCapturer) captureCount(focus atspi.ObjectID) int {
	capturer.mu.Lock()
	defer capturer.mu.Unlock()
	count := 0
	for _, captured := range capturer.captures {
		if captured == focus {
			count++
		}
	}
	return count
}

// caretDocumentNodes lists a document of static text leaves in reading order.
func caretDocumentNodes(root string, text caretTextReader, leaves ...string) []atspi.TreeNode {
	document := atspi.NewSnapshot(root, "", "document web", "", "")
	document.BusName = webID(root).BusName
	nodes := []atspi.TreeNode{{Snapshot: document}}
	for _, leaf := range leaves {
		snapshot := atspi.NewSnapshot(leaf, "", "static", "", "")
		snapshot.BusName = webID(leaf).BusName
		snapshot.CharacterCount = utf8.RuneCountInString(text[webID(leaf)])
		nodes[0].Children = append(nodes[0].Children, webID(leaf))
		nodes = append(nodes, atspi.TreeNode{Snapshot: snapshot})
	}
	return nodes
}

func caretDocument(t *testing.T, root string, text caretTextReader, leaves ...string) *atspi.AccessibleTree {
	t.Helper()
	tree, err := atspi.NewAccessibleTree(webID(root), caretDocumentNodes(root, text, leaves...))
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// startConfiguredWorker applies test-only bounds before the run loop reads them.
func startConfiguredWorker(t *testing.T, capturer TreeCapturer, configure func(*Worker)) (*Worker, context.CancelFunc) {
	t.Helper()
	worker, err := NewWorker(capturer, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if configure != nil {
		configure(worker)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := worker.Start(ctx); err != nil {
		cancel()
		t.Fatal(err)
	}
	return worker, cancel
}

func waitCapture(t *testing.T, capturer *turnoverCapturer, want atspi.ObjectID) {
	t.Helper()
	select {
	case focus := <-capturer.captured:
		if focus != want {
			t.Fatalf("captured %v, want %v", focus, want)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for capture of %v", want)
	}
}

func expectNoResult(t *testing.T, worker *Worker) {
	t.Helper()
	select {
	case result := <-worker.Results():
		t.Fatalf("unexpected result %+v", result)
	case <-time.After(50 * time.Millisecond):
	}
}

func retiredDocument(path string) error {
	return fmt.Errorf("%w: bus %q path %q", atspi.ErrDocumentRetired, webID(path).BusName, path)
}

// The first deliverable, case one: Down arrives after the old document root
// died and before the browser focuses its replacement. The command must not
// report a lost location, must not run on the new page, and the next key on
// the new page must work without any recovery keystroke.
func TestDocumentRootTurnoverRetiresCommandForReplacementPage(t *testing.T) {
	text := caretTextReader{
		webID("/oldA"): "Old first", webID("/oldB"): "Old second",
		webID("/newA"): "New first", webID("/newB"): "New second",
	}
	capturer := newTurnoverCapturer(text)
	old := caretDocument(t, "/old", text, "/oldA", "/oldB")
	capturer.set(webID("/old"), old, nil)
	worker, cancel := startConfiguredWorker(t, capturer, func(worker *Worker) {
		// Long enough that only the replacement can end the wait.
		worker.documentReplacementWait = time.Minute
	})
	defer cancel()
	worker.SyncFocus(webID("/old"))
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	waitCapture(t, capturer, webID("/old"))
	if result := waitResult(t, worker); result.Err != nil || !result.Moved {
		t.Fatalf("first line on old page = %+v", result)
	}
	placements := capturer.placementCount()

	// Navigation destroys the old root. The adapter drops its retained
	// nodes, and capture reports the root itself as defunct.
	old.Invalidate(webID("/old"))
	capturer.set(webID("/old"), nil, retiredDocument("/old"))
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	waitCapture(t, capturer, webID("/old"))
	fresh := caretDocument(t, "/new", text, "/newA", "/newB")
	capturer.set(webID("/new"), fresh, nil)
	worker.HandOffFocus(webID("/new"))
	result := waitResult(t, worker)
	if !errors.Is(result.Err, ErrSuperseded) || result.Moved {
		t.Fatalf("command racing document turnover = %+v", result)
	}
	if capturer.placementCount() != placements || capturer.captureCount(webID("/new")) != 0 {
		t.Fatalf("old command touched the new page: placements %d -> %d, new captures %d",
			placements, capturer.placementCount(), capturer.captureCount(webID("/new")))
	}

	// The browser finishes loading the replacement. A fresh key works.
	worker.ResetDocument(webID("/new"), webID("/new"))
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	waitCapture(t, capturer, webID("/new"))
	result = waitResult(t, worker)
	if result.Err != nil || !result.Moved || result.DocumentPosition.Document.ID() != webID("/new") ||
		!worker.CurrentDocumentResult(result) {
		t.Fatalf("first key on the replacement page = %+v", result)
	}
}

// Without any replacement, the failure stands, is reported once, and the
// worker remains usable. Its error identifies the retired document so the
// reader can return page keys to the browser.
func TestDocumentRootTurnoverWithoutReplacementReportsFailureOnce(t *testing.T) {
	text := caretTextReader{webID("/oldA"): "Old first", webID("/oldB"): "Old second"}
	capturer := newTurnoverCapturer(text)
	old := caretDocument(t, "/old", text, "/oldA", "/oldB")
	capturer.set(webID("/old"), old, nil)
	worker, cancel := startConfiguredWorker(t, capturer, func(worker *Worker) {
		worker.documentReplacementWait = 10 * time.Millisecond
	})
	defer cancel()
	worker.SyncFocus(webID("/old"))
	if err := worker.MoveDocument(DocumentParagraph, 0, false); err != nil {
		t.Fatal(err)
	}
	waitCapture(t, capturer, webID("/old"))
	waitResult(t, worker)
	old.Invalidate(webID("/old"))
	capturer.set(webID("/old"), nil, retiredDocument("/old"))
	started := time.Now()
	if err := worker.MoveDocument(DocumentParagraph, 0, false); err != nil {
		t.Fatal(err)
	}
	result := waitResult(t, worker)
	if !errors.Is(result.Err, atspi.ErrDocumentRetired) || !errors.Is(result.Err, atspi.ErrStaleObject) || result.Moved {
		t.Fatalf("retired document without replacement = %+v", result)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("bounded wait took %v", elapsed)
	}
	expectNoResult(t, worker)
}

// A load reset during the wait supersedes the command exactly as a focus
// event does; its result also belongs to the old generation.
func TestDocumentRootTurnoverRetiredByLoadReset(t *testing.T) {
	text := caretTextReader{webID("/oldA"): "Old first", webID("/oldB"): "Old second"}
	capturer := newTurnoverCapturer(text)
	old := caretDocument(t, "/old", text, "/oldA", "/oldB")
	capturer.set(webID("/old"), old, nil)
	worker, cancel := startConfiguredWorker(t, capturer, func(worker *Worker) {
		worker.documentReplacementWait = time.Minute
	})
	defer cancel()
	worker.SyncFocus(webID("/old"))
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	waitCapture(t, capturer, webID("/old"))
	waitResult(t, worker)
	old.Invalidate(webID("/old"))
	capturer.set(webID("/old"), nil, retiredDocument("/old"))
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	waitCapture(t, capturer, webID("/old"))
	worker.ResetDocument(webID("/new"), webID("/new"))
	result := waitResult(t, worker)
	if !errors.Is(result.Err, ErrSuperseded) || worker.CurrentDocumentResult(result) {
		t.Fatalf("command across a load = %+v", result)
	}
}

// The first deliverable, case two: only a paragraph dies while the document
// survives. The command recovers through the live root and completes exactly
// once, from the recovered paragraph rather than the top of the page.
func TestDocumentSurvivingRootRecoversParagraphOnce(t *testing.T) {
	text := caretTextReader{
		webID("/p1"): "Alpha line", webID("/p2"): "Beta line", webID("/p3"): "Gamma line",
		webID("/p2b"): "Beta line",
	}
	capturer := newTurnoverCapturer(text)
	original := caretDocument(t, "/doc", text, "/p1", "/p2", "/p3")
	capturer.set(webID("/doc"), original, nil)
	worker, cancel := startConfiguredWorker(t, capturer, nil)
	defer cancel()
	worker.SyncFocus(webID("/doc"))
	for range 2 {
		if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
			t.Fatal(err)
		}
	}
	waitCapture(t, capturer, webID("/doc"))
	waitResult(t, worker)
	if result := waitResult(t, worker); result.Err != nil || result.DocumentPosition.Object.ID() != webID("/p2") {
		t.Fatalf("setup did not reach the second paragraph: %+v", result)
	}
	placements := capturer.placementCount()

	// The page rebuilds the second paragraph under the surviving root.
	original.Invalidate(webID("/p2"))
	capturer.refreshInPlace(t, webID("/doc"), original, webID("/doc"), caretDocumentNodes("/doc", text, "/p1", "/p2b", "/p3"))
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	result := waitResult(t, worker)
	if result.Err != nil || !result.Moved || result.DocumentPosition.Object.ID() != webID("/p3") ||
		result.DocumentCaretText != "Gamma line" {
		t.Fatalf("recovered paragraph move = object %v text %q moved %v error %v attempts %+v",
			result.DocumentPosition.Object.ID(), result.DocumentCaretText, result.Moved, result.Err, result.DocumentDiagnostics.Attempts)
	}
	if got := capturer.placementCount() - placements; got != 1 {
		t.Fatalf("native placements for one command = %d", got)
	}
	expectNoResult(t, worker)
}

// paragraphDocumentNodes lists a document whose text leaves sit in one
// paragraph, as most page text does.
func paragraphDocumentNodes(text caretTextReader, leaves ...string) []atspi.TreeNode {
	document := atspi.NewSnapshot("/doc", "", "document web", "", "")
	document.BusName = webID("/doc").BusName
	paragraph := atspi.NewSnapshot("/para", "", "paragraph", "", "")
	paragraph.BusName = webID("/para").BusName
	nodes := []atspi.TreeNode{{Snapshot: document, Children: []atspi.ObjectID{webID("/para")}}, {Snapshot: paragraph}}
	for _, leaf := range leaves {
		snapshot := atspi.NewSnapshot(leaf, "", "static", "", "")
		snapshot.BusName = webID(leaf).BusName
		snapshot.CharacterCount = utf8.RuneCountInString(text[webID(leaf)])
		paragraph.CharacterCount += snapshot.CharacterCount
		nodes[1].Children = append(nodes[1].Children, webID(leaf))
		nodes = append(nodes, atspi.TreeNode{Snapshot: snapshot})
	}
	nodes[1].Snapshot = paragraph
	return nodes
}

func paragraphDocument(t *testing.T, text caretTextReader, leaves ...string) *atspi.AccessibleTree {
	t.Helper()
	tree, err := atspi.NewAccessibleTree(webID("/doc"), paragraphDocumentNodes(text, leaves...))
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// The same deliverable for the common structure: the text leaf is rebuilt
// inside a surviving paragraph.
func TestDocumentSurvivingParagraphRecoversTextLeafOnce(t *testing.T) {
	text := caretTextReader{
		webID("/t1"): "Alpha line\n", webID("/t2"): "Beta line\n", webID("/t3"): "Gamma line",
		webID("/t2b"): "Beta line\n",
	}
	capturer := newTurnoverCapturer(text)
	original := paragraphDocument(t, text, "/t1", "/t2", "/t3")
	capturer.set(webID("/doc"), original, nil)
	worker, cancel := startConfiguredWorker(t, capturer, nil)
	defer cancel()
	worker.SyncFocus(webID("/doc"))
	reached := atspi.ObjectID{}
	for range 4 {
		if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
			t.Fatal(err)
		}
		result := waitResult(t, worker)
		if result.Err != nil {
			t.Fatalf("setup move = %+v", result)
		}
		if reached = result.DocumentPosition.Object.ID(); reached == webID("/t2") {
			break
		}
	}
	if reached != webID("/t2") {
		t.Fatalf("setup reached %v, want /t2", reached)
	}
	placements := capturer.placementCount()
	original.Invalidate(webID("/t2"))
	capturer.refreshInPlace(t, webID("/doc"), original, webID("/doc"), paragraphDocumentNodes(text, "/t1", "/t2b", "/t3"))
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	result := waitResult(t, worker)
	if result.Err != nil || !result.Moved || result.DocumentPosition.Object.ID() != webID("/t3") {
		t.Fatalf("recovered text leaf move = object %v text %q moved %v error %v attempts %+v",
			result.DocumentPosition.Object.ID(), result.DocumentCaretText, result.Moved, result.Err, result.DocumentDiagnostics.Attempts)
	}
	if got := capturer.placementCount() - placements; got != 1 {
		t.Fatalf("native placements for one command = %d", got)
	}
	expectNoResult(t, worker)
}

// inputClock is a fake input listener: it reports the newest key press time
// it has observed, which can lag the commands delivered separately.
type inputClock struct {
	observed atomic.Uint32
	tab      atomic.Uint32
}

func (clock *inputClock) observe(time uint32) { clock.observed.Store(time) }
func (clock *inputClock) read() input.Activity {
	return input.Activity{LastPress: clock.observed.Load(), LastTabPress: clock.tab.Load()}
}

func clockedWorker(t *testing.T, capturer TreeCapturer, clock *inputClock) (*Worker, context.CancelFunc) {
	t.Helper()
	return startConfiguredWorker(t, capturer, func(worker *Worker) {
		if err := worker.SetInputClock(clock.read); err != nil {
			t.Fatal(err)
		}
	})
}

// H, Tab, Shift+Tab while the worker is busy: focus returns to the same
// object, but the user moved it after H. The late H must neither move the
// cursor nor place the native caret, and queued commands from before the
// handoff retire too. A key pressed afterwards works.
func TestHandOffFocusRetiresCommandsFromEarlierInput(t *testing.T) {
	text := caretTextReader{webID("/a"): "Alpha", webID("/b"): "Beta", webID("/c"): "Gamma"}
	capturer := newTurnoverCapturer(text)
	capturer.set(webID("/doc"), caretDocument(t, "/doc", text, "/a", "/b", "/c"), nil)
	capturer.block = make(chan struct{})
	clock := &inputClock{}
	worker, cancel := clockedWorker(t, capturer, clock)
	defer cancel()
	worker.SyncFocus(webID("/doc"))
	clock.observe(1000)
	if err := worker.MoveDocumentCaretFrom(CommandInput{Time: 1000}, CaretNextLine); err != nil {
		t.Fatal(err)
	}
	waitCapture(t, capturer, webID("/doc"))
	clock.observe(1100)
	if err := worker.MoveDocumentCaretFrom(CommandInput{Time: 1100}, CaretNextLine); err != nil {
		t.Fatal(err)
	}
	clock.observe(1200) // Tab
	worker.HandOffFocus(webID("/b"))
	clock.observe(1300) // Shift+Tab
	worker.HandOffFocus(webID("/doc"))
	close(capturer.block)
	result := waitResult(t, worker)
	if !errors.Is(result.Err, ErrSuperseded) && worker.CurrentDocumentResult(result) {
		t.Fatalf("late command after A to B to A was current: %+v", result)
	}
	if capturer.placementCount() != 0 {
		t.Fatalf("late command placed the native caret %d times", capturer.placementCount())
	}
	expectNoResult(t, worker)

	clock.observe(1400)
	if err := worker.MoveDocumentCaretFrom(CommandInput{Time: 1400}, CaretNextLine); err != nil {
		t.Fatal(err)
	}
	result = waitResult(t, worker)
	if result.Err != nil || !result.Moved || !worker.CurrentDocumentResult(result) {
		t.Fatalf("command after the handoff = %+v", result)
	}
}

// Tab then Down typed quickly: Down is queued before the Tab's focus event is
// handled. That focus came from earlier input, so Down runs from it. This
// holds whether the input listener has already seen Down, has seen only Tab,
// or lags both.
func TestHandOffFocusKeepsCommandIssuedAfterTheInput(t *testing.T) {
	for _, observed := range []uint32{2000, 1900, 1800} {
		text := caretTextReader{webID("/a"): "Alpha", webID("/b"): "Beta"}
		capturer := newTurnoverCapturer(text)
		tree := caretDocument(t, "/doc", text, "/a", "/b")
		// The adapter captures a focused child through its document ancestry.
		capturer.set(webID("/doc"), tree, nil)
		capturer.set(webID("/a"), tree, nil)
		clock := &inputClock{}
		worker, cancel := clockedWorker(t, capturer, clock)
		worker.SyncFocus(webID("/doc"))
		// Tab pressed at 1900, Down at 2000; the listener has seen up to
		// the observed time when the Tab focus event is handled.
		clock.observe(observed)
		if err := worker.MoveDocumentCaretFrom(CommandInput{Time: 2000}, CaretNextLine); err != nil {
			t.Fatal(err)
		}
		worker.HandOffFocus(webID("/a"))
		result := waitResult(t, worker)
		cancel()
		if result.Err != nil || !result.Moved || !worker.CurrentDocumentResult(result) {
			t.Fatalf("command typed after Tab, listener at %d = %+v", observed, result)
		}
	}
}

// A listener that has not yet seen the Tab behind a handoff cannot retire
// anything newer than what it has seen; it never retires the wrong command.
func TestHandOffFocusWithLaggingListenerRetiresOnlyOlderCommands(t *testing.T) {
	for _, observed := range []uint32{1100, 1200} {
		t.Run(fmt.Sprint(observed), func(t *testing.T) {
			text := caretTextReader{webID("/a"): "Alpha", webID("/b"): "Beta", webID("/c"): "Gamma"}
			capturer := newTurnoverCapturer(text)
			capturer.set(webID("/doc"), caretDocument(t, "/doc", text, "/a", "/b", "/c"), nil)
			capturer.block = make(chan struct{})
			clock := &inputClock{}
			worker, cancel := clockedWorker(t, capturer, clock)
			defer cancel()
			worker.SyncFocus(webID("/doc"))
			// H1 at 1000 starts a capture; Tab at 1100; H2 at 1200 is queued.
			if err := worker.MoveDocumentCaretFrom(CommandInput{Time: 1000}, CaretNextLine); err != nil {
				t.Fatal(err)
			}
			waitCapture(t, capturer, webID("/doc"))
			if err := worker.MoveDocumentCaretFrom(CommandInput{Time: 1200}, CaretNextLine); err != nil {
				t.Fatal(err)
			}
			clock.tab.Store(1100)
			clock.observe(observed)
			worker.HandOffFocus(webID("/doc2"))
			worker.HandOffFocus(webID("/doc"))
			close(capturer.block)
			first := waitResult(t, worker)
			if worker.CurrentDocumentResult(first) && !errors.Is(first.Err, ErrSuperseded) {
				t.Fatalf("command before the Tab survived: %+v", first)
			}
			second := waitResult(t, worker)
			if second.Err != nil || !second.Moved || !worker.CurrentDocumentResult(second) {
				t.Fatalf("command after the Tab = %+v", second)
			}
		})
	}
}

// Caret following and placement echoes use SyncFocus. They never retire a
// queued command, even when newer input has arrived meanwhile.
func TestSyncFocusKeepsQueuedNavigation(t *testing.T) {
	text := caretTextReader{webID("/a"): "Alpha", webID("/b"): "Beta", webID("/c"): "Gamma"}
	capturer := newTurnoverCapturer(text)
	capturer.set(webID("/doc"), caretDocument(t, "/doc", text, "/a", "/b", "/c"), nil)
	clock := &inputClock{}
	worker, cancel := clockedWorker(t, capturer, clock)
	defer cancel()
	worker.SyncFocus(webID("/doc"))
	clock.observe(1000)
	if err := worker.MoveDocumentCaretFrom(CommandInput{Time: 1000}, CaretNextLine); err != nil {
		t.Fatal(err)
	}
	first := waitResult(t, worker)
	clock.observe(1100)
	worker.SyncFocus(first.DocumentPosition.Object.ID())
	if err := worker.MoveDocumentCaretFrom(CommandInput{Time: 1100}, CaretNextLine); err != nil {
		t.Fatal(err)
	}
	if result := waitResult(t, worker); result.Err != nil || !result.Moved || !worker.CurrentDocumentResult(result) {
		t.Fatalf("navigation after a caret echo = %+v", result)
	}
}

// Input server time wraps after about 49 days; ordering must survive it.
func TestInputOrderingSurvivesWraparound(t *testing.T) {
	if !inputBefore(^uint32(0)-5, 10) || inputBefore(10, ^uint32(0)-5) {
		t.Fatal("wrapped timestamps were misordered")
	}
	if inputBefore(0, 10) || inputBefore(10, 0) {
		t.Fatal("an unknown timestamp was ordered")
	}
}

// The warm-up cutoff cancels the capture instead of expiring a deadline, so
// the adapter cannot mark a healthy slow provider as hung.
func TestWarmUpCutoffCancelsWithoutDeadline(t *testing.T) {
	text := caretTextReader{webID("/a"): "Alpha"}
	capturer := newTurnoverCapturer(text)
	capturer.set(webID("/doc"), caretDocument(t, "/doc", text, "/a"), nil)
	capturer.block = make(chan struct{})
	worker, cancel := startConfiguredWorker(t, capturer, func(worker *Worker) {
		worker.speculativeCutoff = 10 * time.Millisecond
	})
	defer cancel()
	worker.SyncFocus(webID("/doc"))
	worker.WarmDocument()
	waitCapture(t, capturer, webID("/doc"))
	select {
	case err := <-capturer.blockedErr:
		if !errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("warm-up ended with %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("warm-up cutoff did not end the capture")
	}
}

// A key pressed while the warm-up is capturing the same document removes the
// cutoff. The command then reuses the warm capture instead of a second one.
func TestDocumentCommandExtendsWarmUp(t *testing.T) {
	text := caretTextReader{webID("/a"): "Alpha", webID("/b"): "Beta"}
	capturer := newTurnoverCapturer(text)
	capturer.set(webID("/doc"), caretDocument(t, "/doc", text, "/a", "/b"), nil)
	capturer.block = make(chan struct{})
	worker, cancel := startConfiguredWorker(t, capturer, func(worker *Worker) {
		worker.speculativeCutoff = 20 * time.Millisecond
	})
	defer cancel()
	worker.SyncFocus(webID("/doc"))
	worker.WarmDocument()
	waitCapture(t, capturer, webID("/doc"))
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-capturer.blockedErr:
		t.Fatalf("demanded warm-up was cut off: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	capturer.mu.Lock()
	release := capturer.block
	capturer.block = nil
	capturer.mu.Unlock()
	close(release)
	result := waitResult(t, worker)
	if result.Err != nil || !result.Moved {
		t.Fatalf("command after an extended warm-up = %+v", result)
	}
	if count := capturer.captureCount(webID("/doc")); count != 1 {
		t.Fatalf("captures = %d, want the warm capture only", count)
	}
}

// A load or tab switch cancels warm-up work for the previous generation.
func TestDocumentResetCancelsWarmUp(t *testing.T) {
	text := caretTextReader{webID("/a"): "Alpha"}
	capturer := newTurnoverCapturer(text)
	capturer.set(webID("/doc"), caretDocument(t, "/doc", text, "/a"), nil)
	capturer.block = make(chan struct{})
	worker, cancel := startConfiguredWorker(t, capturer, func(worker *Worker) {
		worker.speculativeCutoff = time.Minute
	})
	defer cancel()
	worker.SyncFocus(webID("/doc"))
	worker.WarmDocument()
	waitCapture(t, capturer, webID("/doc"))
	worker.ResetDocument(webID("/other"), webID("/other"))
	select {
	case err := <-capturer.blockedErr:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("superseded warm-up ended with %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("document reset did not cancel the warm-up")
	}
}

// The focus event may precede a load event (or the provider may never send a
// load event). Earlier queued keys must retire with the failed command, but a
// key issued after the new focus was reported can navigate the replacement.
func TestDocumentRetirementDropsQueuedCommandsBeforeNewFocus(t *testing.T) {
	text := caretTextReader{webID("/newA"): "New first", webID("/newB"): "New second"}
	capturer := newTurnoverCapturer(text)
	capturer.set(webID("/old"), nil, retiredDocument("/old"))
	capturer.set(webID("/new"), caretDocument(t, "/new", text, "/newA", "/newB"), nil)
	capturer.block = make(chan struct{})
	worker, cancel := startConfiguredWorker(t, capturer, nil)
	defer cancel()
	worker.SyncFocus(webID("/old"))
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	waitCapture(t, capturer, webID("/old"))
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	worker.HandOffFocus(webID("/new"))
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	close(capturer.block)
	if result := waitResult(t, worker); !errors.Is(result.Err, ErrSuperseded) {
		t.Fatalf("first command = %+v", result)
	}
	result := waitResult(t, worker)
	if result.Err != nil || !result.Moved || result.DocumentPosition.Document.ID() != webID("/new") {
		t.Fatalf("command on new page = %+v", result)
	}
	expectNoResult(t, worker)
	if got := capturer.placementCount(); got != 1 {
		t.Fatalf("placements = %d, want only the new command", got)
	}
}

func TestDocumentRetirementSuppressesQueuedFailures(t *testing.T) {
	capturer := newTurnoverCapturer(nil)
	capturer.set(webID("/old"), nil, retiredDocument("/old"))
	capturer.block = make(chan struct{})
	worker, cancel := startConfiguredWorker(t, capturer, func(worker *Worker) {
		worker.documentReplacementWait = 10 * time.Millisecond
	})
	defer cancel()
	worker.SyncFocus(webID("/old"))
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	waitCapture(t, capturer, webID("/old"))
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	close(capturer.block)
	if result := waitResult(t, worker); !errors.Is(result.Err, atspi.ErrDocumentRetired) {
		t.Fatalf("first failure = %+v", result)
	}
	expectNoResult(t, worker)
	if got := capturer.captureCount(webID("/old")); got != 1 {
		t.Fatalf("captures of retired page = %d", got)
	}
}

// Demand can arrive before the queued warm-up starts, including when focus
// processing or another review request is occupying the worker.
func TestQueuedDocumentCommandExtendsWarmUpBeforeCaptureStarts(t *testing.T) {
	text := caretTextReader{webID("/a"): "Alpha", webID("/b"): "Beta"}
	capturer := newTurnoverCapturer(text)
	capturer.set(webID("/doc"), caretDocument(t, "/doc", text, "/a", "/b"), nil)
	capturer.block = make(chan struct{})
	worker, err := NewWorker(capturer, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	worker.speculativeCutoff = 10 * time.Millisecond
	worker.SyncFocus(webID("/doc"))
	worker.WarmDocument()
	if err := worker.MoveDocumentCaret(CaretNextLine); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	waitCapture(t, capturer, webID("/doc"))
	select {
	case err := <-capturer.blockedErr:
		t.Fatalf("warm-up with a queued command was cut off: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(capturer.block)
	if result := waitResult(t, worker); result.Err != nil || !result.Moved {
		t.Fatalf("command after warm-up = %+v", result)
	}
	if got := capturer.captureCount(webID("/doc")); got != 1 {
		t.Fatalf("captures = %d, want one warm capture", got)
	}
}

// The focus can change during a native read after the cursor's tree is warm,
// with no recapture needed. The retired move must not advance the saved
// virtual position when the user returns to that same anchor.
type blockedCaretCapturer struct {
	*turnoverCapturer
	blockNext atomic.Bool
	reading   chan struct{}
	release   chan struct{}
}

func (capturer *blockedCaretCapturer) ReadDocumentCaret(ctx context.Context, ref atspi.ObjectReference, offset int, unit atspi.DocumentCaretUnit) (atspi.DocumentCaretText, error) {
	if capturer.blockNext.Swap(false) {
		close(capturer.reading)
		select {
		case <-capturer.release:
		case <-ctx.Done():
			return atspi.DocumentCaretText{}, ctx.Err()
		}
	}
	return capturer.caretTextReader.ReadDocumentCaret(ctx, ref, offset, unit)
}

func TestSupersededNativeReadPreservesVirtualLocation(t *testing.T) {
	text := caretTextReader{webID("/a"): "Alpha"}
	capturer := &blockedCaretCapturer{turnoverCapturer: newTurnoverCapturer(text), reading: make(chan struct{}), release: make(chan struct{})}
	capturer.set(webID("/doc"), caretDocument(t, "/doc", text, "/a"), nil)
	clock := &inputClock{}
	worker, cancel := clockedWorker(t, capturer, clock)
	defer cancel()
	worker.SyncFocus(webID("/doc"))
	if err := worker.MoveDocumentCaretFrom(CommandInput{Time: 1000}, CaretDocumentStart); err != nil {
		t.Fatal(err)
	}
	first := waitResult(t, worker)
	if first.Err != nil || !first.Moved || first.DocumentPosition.Offset != 0 {
		t.Fatalf("initial virtual location = %+v", first)
	}
	capturer.blockNext.Store(true)
	clock.observe(1100)
	if err := worker.MoveDocumentCaretFrom(CommandInput{Time: 1100}, CaretNextCharacter); err != nil {
		t.Fatal(err)
	}
	select {
	case <-capturer.reading:
	case <-time.After(time.Second):
		t.Fatal("navigation never started its native read")
	}
	clock.observe(1200)
	worker.HandOffFocus(webID("/chrome"))
	clock.observe(1300)
	worker.HandOffFocus(webID("/doc"))
	close(capturer.release)
	if result := waitResult(t, worker); worker.CurrentDocumentResult(result) {
		t.Fatal("retired native read was current")
	}
	if err := worker.MoveDocumentCaretFrom(CommandInput{Time: 1400}, CaretNextCharacter); err != nil {
		t.Fatal(err)
	}
	result := waitResult(t, worker)
	if result.Err != nil || !result.Moved || result.DocumentPosition.Offset != 1 || result.DocumentCaretText != "l" {
		t.Fatalf("retired move changed saved position: %+v", result)
	}
}

func TestStructuralRepeatPreservesInputOwnership(t *testing.T) {
	worker, err := NewWorker(newTurnoverCapturer(nil), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	clock := &inputClock{}
	clock.tab.Store(1100)
	clock.observe(1200)
	if err := worker.SetInputClock(clock.read); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		first, next uint32
		split       bool
	}{
		{1000, 1200, true},
		{1200, 1300, false},
		{1000, 1050, false},
		{1000, 0, true},
		{0, 1200, true},
		{0, 0, false},
	} {
		if got := worker.documentRepeatCrossesHandoff(request{inputTime: test.first}, request{inputTime: test.next}); got != test.split {
			t.Fatalf("repeat across timestamps %d and %d: split = %v, want %v", test.first, test.next, got, test.split)
		}
	}
}

// An internal recovery of a missing focus to the same document root is not
// a browser focus event and cannot satisfy a later replacement wait.
func TestRecoveredFocusDoesNotPretendDocumentWasReplaced(t *testing.T) {
	worker, err := NewWorker(newTurnoverCapturer(nil), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	worker.SyncFocus(webID("/old_child"))
	owner := worker.currentDocumentOwner()
	if !worker.recoverDocumentFocus(webID("/old_child"), webID("/doc"), owner.epoch) {
		t.Fatal("could not recover missing focus")
	}
	if worker.currentDocumentOwner() != owner {
		t.Fatal("internal focus recovery appeared to replace the document")
	}
	worker.HandOffFocus(webID("/new_document"))
	if worker.currentDocumentOwner() == owner {
		t.Fatal("real document replacement did not change the owner")
	}
}
