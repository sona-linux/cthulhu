// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
)

// Each case pins one rule of the merged echo and retained-focus decision,
// with its opposite case where one exists.
func TestDecideNavigationEvent(t *testing.T) {
	snapshot := func(path, role string) atspi.Snapshot {
		return atspi.Snapshot{BusName: ":1.7", Path: path, Role: role}
	}
	document := snapshot("/doc", "document web")
	target := snapshot("/heading", "heading")
	child := snapshot("/new-child", "static")
	button := snapshot("/button", "push button")
	button.Focusable = true
	editor := snapshot("/editor", "entry")
	editor.Editable = true
	live := snapshot("/status", "section")
	live.LiveRegion = true
	otherDocument := snapshot("/other-doc", "document web")
	frame := snapshot("/iframe", "internal frame")
	chatDocument := snapshot("/chat", "document web")
	chatDocument.BrailleContext = []atspi.Snapshot{frame, document}
	menu := snapshot("/menu", "menu item")
	echoing := navigationEventFacts{ready: true, browsing: true, document: document.ID(),
		navigationTarget: target.ID(), navigationDocument: document.ID()}
	browsing := navigationEventFacts{ready: true, browsing: true, document: document.ID()}
	for _, test := range []struct {
		name  string
		base  navigationEventFacts
		event string
		from  atspi.Snapshot
		edit  func(*navigationEventFacts)
		want  navigationEventDecision
	}{
		{"focus on the navigation target", echoing, atspi.FocusEvent, target, nil, navigationEchoEvent},
		{"caret on the navigation target", echoing, atspi.CaretEvent, target, nil, navigationEchoEvent},
		{"focus on an uncaptured child", echoing, atspi.FocusEvent, child, nil, navigationEchoEvent},
		{"name change from the page", echoing, atspi.AccessibleNameEvent, child, nil, navigationEchoEvent},
		{"name change on a button", echoing, atspi.AccessibleNameEvent, button, nil, presentNavigationEvent},
		{"name change in a live region", echoing, atspi.AccessibleNameEvent, live, nil, presentNavigationEvent},
		{"window activation is a surface change", echoing, atspi.WindowActivatedEvent, document, nil, presentNavigationEvent},
		{"menu focus is a surface change", echoing, atspi.FocusEvent, menu, nil, presentNavigationEvent},
		{"editor focus is a surface change", echoing, atspi.FocusEvent, editor, nil, presentNavigationEvent},
		{"verified chrome focus is a surface change", echoing, atspi.FocusEvent, button,
			func(facts *navigationEventFacts) { facts.focusOutsideDocument = true }, presentNavigationEvent},
		{"verified chrome focus without a focusable role", browsing, atspi.FocusEvent, child,
			func(facts *navigationEventFacts) { facts.focusOutsideDocument = true; facts.intent = input.LineIntent }, presentNavigationEvent},
		{"pending Tab supersedes an echo", echoing, atspi.FocusEvent, target,
			func(facts *navigationEventFacts) { facts.pendingTabFocus = true }, presentNavigationEvent},
		{"name change in a new document", echoing, atspi.AccessibleNameEvent, child,
			func(facts *navigationEventFacts) { facts.inOtherNavigationDocument = true }, presentNavigationEvent},
		{"focus in a page dialog", echoing, atspi.FocusEvent, button,
			func(facts *navigationEventFacts) { facts.inForeignDialog = true }, presentNavigationEvent},
		{"focus in a replacement document", echoing, atspi.FocusEvent, child,
			func(facts *navigationEventFacts) { facts.inOtherNavigationDocument, facts.inOtherDocument = true, true }, presentNavigationEvent},
		{"another document root", echoing, atspi.FocusEvent, otherDocument, nil, presentNavigationEvent},
		{"embedded document focus during navigation", echoing, atspi.FocusEvent, chatDocument, nil, navigationEchoEvent},
		{"embedded document caret during navigation", echoing, atspi.CaretEvent, chatDocument, nil, navigationEchoEvent},
		{"retained focus on the embedded document", browsing, atspi.FocusedStateEvent, chatDocument, nil, retainedBrowseFocusEvent},
		{"Tab into the embedded document", echoing, atspi.FocusEvent, chatDocument,
			func(facts *navigationEventFacts) { facts.pendingTabFocus = true }, presentNavigationEvent},
		{"embedded document in focus mode", navigationEventFacts{ready: true, document: document.ID()},
			atspi.FocusEvent, chatDocument, nil, presentNavigationEvent},
		{"retained focus on passive text", browsing, atspi.FocusEvent, child, nil, retainedBrowseFocusEvent},
		{"retained focus on the document", browsing, atspi.FocusedStateEvent, document, nil, retainedBrowseFocusEvent},
		{"focus on a control without caret intent", browsing, atspi.FocusEvent, button, nil, presentNavigationEvent},
		{"focus on a control during caret navigation", browsing, atspi.FocusEvent, button,
			func(facts *navigationEventFacts) { facts.intent = input.LineIntent }, retainedBrowseFocusEvent},
		{"pending Tab focus is followed", browsing, atspi.FocusEvent, child,
			func(facts *navigationEventFacts) { facts.pendingTabFocus = true }, presentNavigationEvent},
		{"caret events are never retained", browsing, atspi.CaretEvent, child, nil, presentNavigationEvent},
		{"no retention before browse mode resolves", navigationEventFacts{document: document.ID()}, atspi.FocusEvent, child, nil, presentNavigationEvent},
		{"no retention in focus mode", navigationEventFacts{ready: true, document: document.ID()}, atspi.FocusEvent, child, nil, presentNavigationEvent},
	} {
		t.Run(test.name, func(t *testing.T) {
			facts := test.base
			facts.eventType, facts.source = test.event, test.from
			facts.focusGain = test.event == atspi.FocusEvent || test.event == atspi.FocusedStateEvent || test.event == atspi.WindowActivatedEvent
			if test.edit != nil {
				test.edit(&facts)
			}
			if got := decideNavigationEvent(facts); got != test.want {
				t.Fatalf("decision = %d, want %d", got, test.want)
			}
		})
	}
}
