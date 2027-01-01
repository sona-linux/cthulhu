// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"slices"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/review"
)

// navigationEventDecision is how browse navigation treats an event that
// reached the navigation filters.
type navigationEventDecision int

const (
	// presentNavigationEvent lets the event continue to presentation and
	// to the browser controller's focus following.
	presentNavigationEvent navigationEventDecision = iota
	// navigationEchoEvent is the browser echoing the reader's own placement
	// for a navigation command whose echoes have not expired.
	navigationEchoEvent
	// retainedBrowseFocusEvent is the browser re-emitting its retained DOM
	// focus after native caret movement. The browse caret stays where the
	// reader put it, as in Python.
	retainedBrowseFocusEvent
)

// navigationEventFacts holds everything decideNavigationEvent needs. The
// browser controller gathers it once per event, so the decision itself is
// deterministic and reads no shared state.
type navigationEventFacts struct {
	eventType string
	source    atspi.Snapshot
	focusGain bool
	// focusOutsideDocument is a freshly verified chrome focus at load.
	focusOutsideDocument bool
	intent               input.Intent

	// ready and browsing describe the resolved browse mode; document is
	// the resolved top-level web document.
	ready, browsing bool
	document        atspi.ObjectID
	// navigationTarget and navigationDocument belong to the latest reader
	// command. They are empty once newer input ended its echoes.
	navigationTarget, navigationDocument atspi.ObjectID

	// Positive evidence from the event's own bounded ancestry: a different
	// top-level document than navigationDocument or than document, and a
	// page dialog that does not contain the navigation target.
	inOtherNavigationDocument, inOtherDocument, inForeignDialog bool
	// pendingTabFocus is focus gained after a Tab press whose focus has not
	// been followed yet.
	pendingTabFocus bool
}

// decideNavigationEvent replaces two filters that used to run one after
// the other: the navigation echo check and the retained browse focus check.
// A real surface change (window activation, a menu, an editor, verified
// chrome focus) is never an echo. Positive evidence of a replacement
// document, a page dialog or a pending Tab focus is never retained.
func decideNavigationEvent(facts navigationEventFacts) navigationEventDecision {
	source := facts.source
	sourceID := source.ID()
	webDocument := atspi.IsWebDocumentRole(source.Role)
	focus := isFocusEvent(facts.eventType)
	windowActivated := facts.eventType == atspi.WindowActivatedEvent
	menu := isMenuRole(source.Role)
	if windowActivated || menu || source.Editable || facts.focusOutsideDocument || facts.pendingTabFocus ||
		facts.inOtherDocument || facts.inOtherNavigationDocument || facts.inForeignDialog {
		return presentNavigationEvent
	}
	document := facts.navigationDocument
	button := source.Role == "button" || source.Role == "push button" || source.Role == "toggle button"
	if document.Valid() && facts.eventType == atspi.AccessibleNameEvent && !source.LiveRegion && !button &&
		sourceID.BusName == document.BusName {
		return navigationEchoEvent
	}
	if (facts.eventType == atspi.CaretEvent || focus) && (!webDocument || documentContainsSource(document, source)) {
		switch {
		case facts.navigationTarget.Valid() && sourceID == facts.navigationTarget:
			return navigationEchoEvent
		case document.Valid() && sourceID.BusName == document.BusName:
			// Chromium commonly reports the caret or focus on a newly
			// created child of the structural target. The child may be
			// missing from the captured tree, so ancestry cannot be
			// resolved here. Echo handling already ends with the next
			// native input; within that bound, focus and caret events from
			// the target's browser application are echoes. This keeps a
			// child announcement from replacing the structural one and
			// from moving the browse cursor to an uncaptured object.
			return navigationEchoEvent
		}
	}
	if facts.ready && facts.browsing && focus &&
		(!webDocument || documentContainsSource(facts.document, source)) &&
		(webDocument || !source.Focusable ||
			facts.intent == input.LineIntent || facts.intent == input.WordIntent || facts.intent == input.CharacterIntent) {
		// Chromium can re-emit its retained DOM focus after native caret
		// movement. Following it would briefly release the browse grabs and
		// reset structural navigation to the old focused object.
		return retainedBrowseFocusEvent
	}
	return presentNavigationEvent
}

// Chromium can focus an embedded document container when browse navigation
// places the native caret inside an iframe. Its ancestor chain identifies it
// as part of the current page. A matching bus alone could be another tab.
func documentContainsSource(document atspi.ObjectID, source atspi.Snapshot) bool {
	return document.Valid() && (source.ID() == document || slices.ContainsFunc(source.BrailleContext, func(ancestor atspi.Snapshot) bool {
		return ancestor.ID() == document
	}))
}

// navigationEventFacts gathers the facts for one event. Like the echo check
// it replaces, it first ends echo handling for the last reader command when
// newer native input or a pending Tab focus supersedes it, except for events
// that can never be echoes.
func (browser *browserModeController) navigationEventFacts(event atspi.Event, intent input.Intent) navigationEventFacts {
	facts := navigationEventFacts{eventType: event.Type, source: event.Source, focusGain: isFocusGainEvent(event),
		focusOutsideDocument: event.FocusOutsideDocument.Valid(), intent: intent,
		ready: browser.ready, browsing: browser.mode == review.BrowseMode, document: browser.document}
	browser.mutex.Lock()
	activity := browser.RecentInput()
	if event.Type != atspi.WindowActivatedEvent && !isMenuRole(event.Source.Role) && !event.Source.Editable && !facts.focusOutsideDocument {
		// Like Orca, preserve the virtual position while the last input was
		// a reader navigation command. Intent expires; input identity does
		// not. An active passive grab also covers the short interval before
		// dispatch.
		grabActive := false
		if keys, ok := browser.keys.(commandGrabState); ok {
			grabActive = keys.CommandGrabActive()
		}
		if facts.focusGain && browser.pendingTabFocusLocked(activity) ||
			newerInputThanNavigation(activity, browser.navigationInput, browser.navigationPress) && !grabActive {
			browser.navigation = atspi.ObjectID{}
			browser.navigationDocument = atspi.ObjectID{}
		}
	}
	facts.navigationTarget, facts.navigationDocument = browser.navigation, browser.navigationDocument
	facts.inForeignDialog = browser.eventInForeignDialogLocked(event)
	facts.pendingTabFocus = facts.focusGain && browser.pendingTabFocusLocked(activity)
	browser.mutex.Unlock()
	facts.inOtherNavigationDocument = eventInOtherDocument(event, facts.navigationDocument)
	facts.inOtherDocument = eventInOtherDocument(event, facts.document)
	return facts
}

// suppressNavigationEcho reports whether an event is an echo of the reader's
// own placement. The event loop uses decideNavigationEvent directly.
func (browser *browserModeController) suppressNavigationEcho(event atspi.Event) bool {
	return decideNavigationEvent(browser.navigationEventFacts(event, input.NoIntent)) == navigationEchoEvent
}
