// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"testing"
	"time"
)

func TestDelayedEntryNameOwnership(t *testing.T) {
	now := time.Now()
	source := Snapshot{BusName: ":1.42", Path: "/entry", Role: "entry", Editable: true, ToolkitName: "Gecko"}
	event := NewEventWithPayload(FocusEvent, source, "")
	var pending pendingEntryName
	pending.observe(event, 1, 2, now)
	if !pending.current(source.ID(), 1, 2, now.Add(50*time.Millisecond)) {
		t.Fatal("unnamed Gecko entry did not schedule a refresh")
	}
	// Duplicate focus must not extend the bounded query window.
	pending.observe(event, 1, 2, now.Add(300*time.Millisecond))
	if pending.current(source.ID(), 1, 2, now.Add(350*time.Millisecond)) {
		t.Fatal("duplicate focus extended the deadline")
	}
	if pending.current(NewObjectID(":1.42", "/other"), 1, 2, now) ||
		pending.current(source.ID(), 3, 2, now) || pending.current(source.ID(), 1, 3, now) {
		t.Fatal("refresh survived an ownership change")
	}
	for _, kind := range []string{"focus elsewhere", "focus loss", "label arrived", "destroyed", "window deactivated"} {
		t.Run(kind, func(t *testing.T) {
			candidate := pending
			next := event
			switch kind {
			case "focus elsewhere":
				next.Source.Path = "/other"
			case "focus loss":
				next.Type = FocusedStateEvent
			case "label arrived":
				next.Type = AccessibleNameEvent
				next.Source.Name = "Find in page"
			case "destroyed":
				next.Type = DefunctStateEvent
				next.Source.Defunct = true
			case "window deactivated":
				next.Type = WindowDeactivatedEvent
			}
			candidate.observe(next, 1, 2, now)
			if candidate.current(source.ID(), 1, 2, now) {
				t.Fatal("stale refresh retained")
			}
		})
	}
}

func TestDelayedEntryNameScope(t *testing.T) {
	for _, kind := range []string{"named", "other toolkit", "password", "readonly", "background", "defunct"} {
		t.Run(kind, func(t *testing.T) {
			source := Snapshot{BusName: ":1.42", Path: "/entry", Role: "entry", Editable: true, ToolkitName: "Gecko"}
			event := NewEventWithPayload(FocusEvent, source, "")
			switch kind {
			case "named":
				event.Source.Name = "Search"
			case "other toolkit":
				event.Source.ToolkitName = "gtk"
			case "password":
				event.Source.Role = "password text"
			case "readonly":
				event.Source.Editable = false
			case "background":
				event.ForegroundMismatch = true
			case "defunct":
				event.Source.Defunct = true
			}
			var pending pendingEntryName
			pending.observe(event, 1, 2, time.Now())
			if pending.event.Source.ID().Valid() {
				t.Fatal("unrelated entry scheduled a refresh")
			}
		})
	}
}
