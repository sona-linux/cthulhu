// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import "testing"

func TestDocumentAnswersDiscardedByContentEvents(t *testing.T) {
	for _, eventType := range []string{
		ChildrenAddedEvent, ChildrenRemovedEvent, TextInsertedEvent, TextDeletedEvent, AccessibleNameEvent,
		DefunctStateEvent, "object:state-changed:expanded", DocumentLoadCompleteEvent, DocumentReloadEvent,
	} {
		if !changesDocumentAnswers(eventType) {
			t.Errorf("%s left an outdated answer in use", eventType)
		}
	}
	for _, eventType := range []string{
		FocusEvent, FocusedStateEvent, CaretEvent, SelectionChangedEvent, BoundsChangedEvent, WindowActivatedEvent,
	} {
		if changesDocumentAnswers(eventType) {
			t.Errorf("%s made an unchanged object be read again", eventType)
		}
	}
}

func TestRetainedObjectNeedsNativeRead(t *testing.T) {
	if (treeEntry{}).needsNativeRead() {
		t.Error("unchanged object would be read again")
	}
	for name, entry := range map[string]treeEntry{
		"snapshot": {snapshotInvalid: true}, "text": {textInvalid: true}, "geometry": {geometryInvalid: true},
		"children": {childrenInvalid: true}, "unavailable": {childrenUnavailable: true}, "trimmed": {childrenTrimmed: true},
	} {
		if !entry.needsNativeRead() {
			t.Errorf("object with changed %s would be reused", name)
		}
	}
}
