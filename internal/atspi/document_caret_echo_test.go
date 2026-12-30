// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"testing"
	"time"
)

func TestDocumentRoutingSelectionCollapseEcho(t *testing.T) {
	for _, test := range []struct {
		offset, start, end int
		want               uint8
	}{
		{0, 0, 0, 8}, // Selection removal temporarily collapses at zero.
		{1, 0, 0, 4}, // Requested route completes at one.
		{2, 0, 0, 0}, // An unrelated native movement is not an echo.
		{0, 0, 1, 0}, // A fresh native selection must never be swallowed.
		{1, 0, 1, 0},
	} {
		event := NewEvent(CaretEvent, Snapshot{TextCaretKnown: true, SelectionStart: test.start, SelectionEnd: test.end})
		event.Detail1 = test.offset
		if got := documentNavigationEchoBit(event, 1, map[int]bool{0: true, 1: true}); got != test.want {
			t.Fatalf("offset %d, selection %d:%d: bit %d, want %d", test.offset, test.start, test.end, got, test.want)
		}
	}
}

func TestNavigationEchoSurvivesOtherWindowsAndLaterPlacements(t *testing.T) {
	first, second := NewObjectID(":1.3", "/first"), NewObjectID(":1.3", "/second")
	event := func(eventType string, id ObjectID, offset int, mismatch bool) Event {
		event := NewEvent(eventType, Snapshot{BusName: id.BusName, Path: id.Path, TextCaretKnown: true})
		event.Detail1, event.ForegroundMismatch = offset, mismatch
		return event
	}
	hidden, user := NewObjectID(":1.3", "/hidden"), NewObjectID(":1.3", "/user")
	pageFocus := event(FocusedStateEvent, NewObjectID(":1.3", "/page"), 1, false)
	pageFocus.Source.Role = "document web"
	now := time.Now()
	place := func(adapter *Adapter, id ObjectID, offset int) {
		adapter.keepNavigationEcho(now)
		adapter.navigationEcho, adapter.navigationCaretOffset = map[ObjectID]uint8{id: 15}, offset
	}
	for _, test := range []struct {
		name   string
		before []Event
		event  Event
		after  time.Duration
		want   bool
	}{
		{"current echo", nil, event(CaretEvent, second, 3, false), 0, true},
		{"late echo", nil, event(CaretEvent, first, 7, false), 0, true},
		{"late echo after current", []Event{event(CaretEvent, second, 3, false)}, event(CaretEvent, first, 7, false), 0, true},
		{"echo only once", []Event{event(CaretEvent, first, 7, false)}, event(CaretEvent, first, 7, false), 0, false},
		{"other offset", nil, event(CaretEvent, first, 6, false), 0, false},
		{"expired", nil, event(CaretEvent, first, 7, false), 2 * navigationEchoLifetime, false},
		{"Tab back to the earlier object", nil, event(FocusEvent, first, 0, false), 0, false},
		{"hidden window focus between", []Event{event(FocusedStateEvent, hidden, 1, true)}, event(CaretEvent, second, 3, false), 0, true},
		{"page focus between", []Event{pageFocus}, event(CaretEvent, second, 3, false), 0, true},
		{"control focus between", []Event{event(FocusEvent, user, 0, false)}, event(CaretEvent, second, 3, false), 0, false},
		{"user moved between", []Event{event(CaretEvent, user, 1, false)}, event(CaretEvent, first, 7, false), 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			adapter := &Adapter{}
			place(adapter, first, 7)
			place(adapter, second, 3)
			for _, before := range test.before {
				adapter.matchNavigationEcho(before, now)
			}
			if got := adapter.matchNavigationEcho(test.event, now.Add(test.after)); got != test.want {
				t.Fatalf("echo = %t, want %t", got, test.want)
			}
		})
	}
}
