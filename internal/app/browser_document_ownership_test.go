// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"fmt"
	"log/slog"
	"sync"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/review"
)

func browseResultHandler(document atspi.Snapshot) (eventReviewHandler, *fakeSpeechQueue, *modeKeys, *browserModeController) {
	queue := &fakeSpeechQueue{spoken: make(chan string, 8), interrupt: make(chan struct{}, 8)}
	keys := &modeKeys{enabled: true}
	browser := newBrowserModeController(nil, keys, nil)
	browser.ready, browser.focus, browser.document = true, document.ID(), document.ID()
	browser.setMode(review.BrowseMode)
	state := &eventLoopState{}
	state.current = document
	handler := eventReviewHandler{state: state, logger: slog.New(slog.DiscardHandler), speech: queue,
		objectReview: &review.Worker{}, browser: browser, focusGate: &focusGate{}, syncForeground: func() {}}
	return handler, queue, keys, browser
}

// A command retired because the page was replaced, or because the user moved
// focus after it, says nothing and leaves the new owner's browse state alone.
func TestSupersededDocumentCommandStaysSilent(t *testing.T) {
	document := atspi.Snapshot{BusName: ":1.42", Path: "/document", Role: "document web"}
	for _, result := range []review.Result{
		{DocumentCaretCommand: review.CaretNextLine, DocumentFocus: document.ID(), Err: review.ErrSuperseded},
		{DocumentTarget: review.DocumentHeading, DocumentFocus: document.ID(), Err: review.ErrSuperseded},
	} {
		handler, queue, keys, browser := browseResultHandler(document)
		handler.handle(result)
		if len(queue.spoken) != 0 {
			t.Fatalf("superseded %+v spoke %q", result.DocumentCaretCommand, <-queue.spoken)
		}
		if !keys.enabled || !browser.ready || browser.mode != review.BrowseMode {
			t.Fatalf("superseded result changed browse ownership: keys %v ready %v mode %v", keys.enabled, browser.ready, browser.mode)
		}
	}
}

// When the document root died and nothing replaced it, the failure is
// reported once and the page keys go back to the browser: there is no page
// for them to act on until a new document is resolved.
func TestRetiredDocumentFailureReleasesBrowseKeys(t *testing.T) {
	document := atspi.Snapshot{BusName: ":1.42", Path: "/document", Role: "document web"}
	retired := fmt.Errorf("%w: bus %q path %q", atspi.ErrDocumentRetired, document.BusName, document.Path)
	for _, result := range []review.Result{
		{DocumentCaretCommand: review.CaretNextLine, DocumentFocus: document.ID(), Err: retired},
		{DocumentTarget: review.DocumentHeading, DocumentFocus: document.ID(), Err: retired},
		{DocumentActivate: true, DocumentFocus: document.ID(), Err: retired},
	} {
		handler, queue, keys, browser := browseResultHandler(document)
		handler.handle(result)
		if len(queue.spoken) != 1 || <-queue.spoken != "Could not find current location." {
			t.Fatal("retired document failure was not reported exactly once")
		}
		if keys.enabled || browser.ready || browser.mode != review.InactiveMode {
			t.Fatalf("retired document kept browse ownership: keys %v ready %v mode %v", keys.enabled, browser.ready, browser.mode)
		}
	}
}

// An ordinary failure inside a live document keeps the page keys, so the
// next key can recover through recapture.
func TestLiveDocumentFailureKeepsBrowseKeys(t *testing.T) {
	document := atspi.Snapshot{BusName: ":1.42", Path: "/document", Role: "document web"}
	handler, queue, keys, browser := browseResultHandler(document)
	handler.handle(review.Result{DocumentCaretCommand: review.CaretNextLine, DocumentFocus: document.ID(), Err: atspi.ErrStaleObject})
	if len(queue.spoken) != 1 || <-queue.spoken != "Could not find current location." {
		t.Fatal("live document failure was not reported exactly once")
	}
	if !keys.enabled || !browser.ready || browser.mode != review.BrowseMode {
		t.Fatalf("live document failure released browse ownership: keys %v ready %v mode %v", keys.enabled, browser.ready, browser.mode)
	}
}

// A page can open a modal while the user navigates. Focus inside a dialog
// that does not contain the navigation target is a real surface change and
// is neither suppressed as an echo nor retained under the browse caret. An
// uncaptured child of the target, and focus inside a dialog the user is
// already reading, remain echoes.
func TestNavigationEchoYieldsToPageDialog(t *testing.T) {
	browser := newBrowserModeController(nil, &modeKeys{}, nil)
	owner := modeContext(t, "heading", false)
	document := atspi.Snapshot{BusName: ":1.42", Path: owner.TopLevel.ID().Path, Role: "document web"}
	section := atspi.Snapshot{BusName: ":1.42", Path: "/section", Role: "section"}
	target := atspi.NewSnapshot("/target", "Target", "heading", "", "")
	target.BusName = ":1.42"
	browser.navigated(review.DocumentPosition{Document: owner.TopLevel, Snapshot: target}, target.ID(), target, section, document)

	child := atspi.NewSnapshot("/new_child", "Child", "static", "", "")
	child.BusName = ":1.42"
	child.BrailleContext = []atspi.Snapshot{target, section, document}
	if !browser.suppressNavigationEcho(atspi.NewEvent(atspi.FocusEvent, child)) {
		t.Fatal("uncaptured child of the target was not treated as an echo")
	}

	dialog := atspi.Snapshot{BusName: ":1.42", Path: "/modal", Role: "dialog"}
	reply := atspi.NewSnapshot("/reply", "Reply", "push button", "", "")
	reply.BusName, reply.Focusable = ":1.42", true
	reply.BrailleContext = []atspi.Snapshot{dialog, document}
	for _, eventType := range []string{atspi.FocusEvent, atspi.FocusedStateEvent, atspi.CaretEvent} {
		if browser.suppressNavigationEcho(atspi.NewEvent(eventType, reply)) {
			t.Fatalf("%s in a newly opened page dialog was suppressed as an echo", eventType)
		}
	}
	if !browser.eventInForeignDialog(atspi.NewEvent(atspi.FocusEvent, reply)) {
		t.Fatal("page dialog focus would be retained under the browse caret")
	}

	// Reading inside the dialog keeps ordinary echo handling there.
	inside := atspi.NewSnapshot("/dialog_heading", "Dialog heading", "heading", "", "")
	inside.BusName = ":1.42"
	browser.navigated(review.DocumentPosition{Document: owner.TopLevel, Snapshot: inside}, inside.ID(), inside, dialog, document)
	if !browser.suppressNavigationEcho(atspi.NewEvent(atspi.FocusEvent, reply)) {
		t.Fatal("echo inside the dialog being read was not suppressed")
	}

	// Ancestry that reaches the document without a dialog proves nothing new.
	browser.navigated(review.DocumentPosition{Document: owner.TopLevel, Snapshot: target}, target.ID(), target, section, document)
	plain := atspi.NewSnapshot("/plain", "Plain", "link", "", "")
	plain.BusName, plain.Focusable = ":1.42", true
	plain.BrailleContext = []atspi.Snapshot{section, document, dialog}
	if browser.eventInForeignDialog(atspi.NewEvent(atspi.FocusEvent, plain)) {
		t.Fatal("a dialog outside the web document was attributed to the page")
	}
}

type mutableInputActivity struct {
	mutex    sync.Mutex
	activity input.Activity
}

func (source *mutableInputActivity) RecentInput() input.Activity {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	return source.activity
}

func (source *mutableInputActivity) press(sequence uint64, time uint32) {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	source.activity.InputSequence, source.activity.LastPress = sequence, time
}

// The input listener can report a command's own key press after the
// command itself arrives. That late count must not end the command's echo
// handling; only a key pressed after the command does.
func TestNavigationEchoSurvivesLateInputObservation(t *testing.T) {
	activity := &mutableInputActivity{}
	activity.press(10, 1000) // the previous key
	browser := newBrowserModeController(activity, &modeKeys{}, nil)
	owner := modeContext(t, "heading", false)
	target := atspi.NewSnapshot("/target", "Target", "heading", "", "")
	target.BusName = ":1.42"
	browser.navigated(review.DocumentPosition{Document: owner.TopLevel, Snapshot: target}, target.ID())
	// H pressed at 1100 is delivered before the listener records it.
	browser.observeCommand(input.DocumentNextHeading, 1100)
	activity.press(11, 1100)
	child := atspi.NewSnapshot("/new_child", "Child", "static", "", "")
	child.BusName = ":1.42"
	if !browser.suppressNavigationEcho(atspi.NewEvent(atspi.CaretEvent, child)) {
		t.Fatal("the command's own late-observed key ended its echo handling")
	}
	activity.press(12, 1200) // a native key after the command
	if browser.suppressNavigationEcho(atspi.NewEvent(atspi.CaretEvent, child)) {
		t.Fatal("a key pressed after the command kept suppressing native events")
	}
}

// Chromium may report focus on a nonfocusable child of the replacement
// document before delivering the document's own focus or load. Its bounded
// ancestry can distinguish that event from a newly created placement echo.
func TestReplacementDocumentChildFocusRetiresOldNavigation(t *testing.T) {
	owner := modeContext(t, "heading", false)
	document := atspi.Snapshot{BusName: owner.TopLevel.ID().BusName, Path: owner.TopLevel.ID().Path, Role: "document web"}
	resultHandler, _, keys, browser := browseResultHandler(document)
	target := owner.Ancestors[0]
	browser.navigated(review.DocumentPosition{Document: owner.TopLevel, Snapshot: target}, document.ID(), owner.Ancestors...)
	worker := resultHandler.objectReview
	worker.SyncFocus(document.ID())
	oldEpoch := worker.DocumentEpoch()
	frame := atspi.Snapshot{BusName: document.BusName, Path: "/window", Role: "frame"}
	inner := atspi.Snapshot{BusName: document.BusName, Path: "/inner", Role: "document web"}
	child := atspi.Snapshot{BusName: document.BusName, Path: "/new_child", Role: "static"}

	child.BrailleContext = []atspi.Snapshot{inner, document, frame}
	if !browser.suppressNavigationEcho(atspi.NewEvent(atspi.FocusEvent, child)) {
		t.Fatal("focus inside a nested document of the current page lost echo handling")
	}
	child.BrailleContext = []atspi.Snapshot{inner}
	if !browser.suppressNavigationEcho(atspi.NewEvent(atspi.FocusEvent, child)) {
		t.Fatal("truncated ancestry was mistaken for a replacement page")
	}
	child.BrailleContext = []atspi.Snapshot{inner, frame}
	event := atspi.NewEvent(atspi.FocusEvent, child)
	handler := accessibilityEventHandler{state: resultHandler.state, browser: browser, objectReview: worker, logger: resultHandler.logger}
	if handler.filterNavigationAndNames(event, input.Activity{}, input.NoIntent) {
		t.Fatal("focus in the replacement document was suppressed")
	}
	if worker.DocumentEpoch() == oldEpoch || worker.Focus() != child.ID() || keys.enabled {
		t.Fatal("replacement focus did not retire navigation and begin context resolution")
	}
}

func TestPageDialogFocusRetiresPendingNavigation(t *testing.T) {
	owner := modeContext(t, "heading", false)
	document := atspi.Snapshot{BusName: owner.TopLevel.ID().BusName, Path: owner.TopLevel.ID().Path, Role: "document web"}
	resultHandler, _, keys, browser := browseResultHandler(document)
	target := owner.Ancestors[0]
	browser.navigated(review.DocumentPosition{Document: owner.TopLevel, Snapshot: target}, document.ID(), owner.Ancestors...)
	worker := resultHandler.objectReview
	worker.SyncFocus(document.ID())
	oldEpoch := worker.DocumentEpoch()
	dialog := atspi.Snapshot{BusName: document.BusName, Path: "/dialog", Role: "dialog"}
	child := atspi.Snapshot{BusName: document.BusName, Path: "/dialog_content", Role: "static", BrailleContext: []atspi.Snapshot{dialog, document}}
	handler := accessibilityEventHandler{state: resultHandler.state, browser: browser, objectReview: worker, logger: resultHandler.logger}
	if handler.filterNavigationAndNames(atspi.NewEvent(atspi.FocusEvent, child), input.Activity{}, input.NoIntent) {
		t.Fatal("focus in a page dialog was suppressed")
	}
	if worker.DocumentEpoch() == oldEpoch || worker.Focus() != child.ID() || keys.enabled {
		t.Fatal("dialog focus did not retire pending navigation")
	}
}

func TestPointerPressRetiresPendingDocumentCommands(t *testing.T) {
	document := atspi.Snapshot{BusName: ":1.42", Path: "/document", Role: "document web"}
	resultHandler, _, keys, browser := browseResultHandler(document)
	worker := resultHandler.objectReview
	worker.SyncFocus(document.ID())
	oldEpoch := worker.DocumentEpoch()
	handler := accessibilityEventHandler{state: resultHandler.state, objectReview: worker,
		browser: browser, logger: resultHandler.logger}
	handler.handle(atspi.Event{Type: atspi.MouseButtonEvent})
	if worker.CurrentDocumentResult(review.Result{DocumentEpoch: oldEpoch}) {
		t.Fatal("pointer press did not retire a queued navigation result")
	}
	if worker.Focus() != document.ID() || !keys.enabled {
		t.Fatal("pointer press changed native focus or disabled browse keys")
	}
}

func TestNativeTabFocusSurvivesLaterReaderCommand(t *testing.T) {
	tracker := &input.IntentTracker{}
	keys := &activeCommandKeys{active: true}
	browser := newBrowserModeController(tracker, keys, nil)
	owner := modeContext(t, "heading", false)
	target := owner.Ancestors[0]
	browser.navigated(review.DocumentPosition{Document: owner.TopLevel, Snapshot: target}, owner.TopLevel.ID(), owner.Ancestors...)
	for _, press := range []struct {
		name  string
		stamp uint32
	}{{"h", 1000}, {"Tab", 1100}, {"h", 1200}} {
		event := input.NewKeyEvent(0, true, press.name)
		event.Timestamp = press.stamp
		tracker.Observe(event)
		if press.name == "h" {
			browser.observeCommand(input.DocumentNextHeading, press.stamp)
		}
	}
	child := atspi.Snapshot{BusName: target.BusName, Path: "/tab_target", Role: "link", Focusable: true}
	event := atspi.NewEvent(atspi.FocusEvent, child)
	handler := accessibilityEventHandler{state: &eventLoopState{}, browser: browser, logger: slog.New(slog.DiscardHandler)}
	if handler.filterNavigationAndNames(event, tracker.RecentInput(), input.TypingIntent) {
		t.Fatal("Tab focus was suppressed after a subsequent reader command")
	}
	if browser.focus != child.ID() || browser.pendingTabFocus(tracker.RecentInput()) {
		t.Fatal("real native focus did not consume the earlier Tab press")
	}
}
