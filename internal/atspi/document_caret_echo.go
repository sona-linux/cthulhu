// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"maps"
	"time"
)

const (
	navigationCaretBits        = 4 | 8
	navigationEchoLifetime     = time.Second
	maxEarlierNavigationEchoes = 4
)

// earlierNavigationEcho is a caret placement whose echo had not arrived when
// the next placement was made. Without it, a quick second key press would let
// the late echo pull the reading position back.
type earlierNavigationEcho struct {
	ids              map[ObjectID]uint8
	offset           int
	selectionOffsets map[int]bool
	until            time.Time
}

func (adapter *Adapter) keepNavigationEcho(now time.Time) {
	pending := false
	for _, bits := range adapter.navigationEcho {
		pending = pending || bits&navigationCaretBits != 0
	}
	if !pending {
		return
	}
	if len(adapter.earlierNavigationEchoes) == maxEarlierNavigationEchoes {
		adapter.earlierNavigationEchoes = adapter.earlierNavigationEchoes[1:]
	}
	adapter.earlierNavigationEchoes = append(adapter.earlierNavigationEchoes, earlierNavigationEcho{
		ids: maps.Clone(adapter.navigationEcho), offset: adapter.navigationCaretOffset,
		selectionOffsets: adapter.navigationSelectionOffsets, until: now.Add(navigationEchoLifetime)})
}

func (adapter *Adapter) clearNavigationEcho() {
	clear(adapter.navigationEcho)
	adapter.earlierNavigationEchoes = nil
}

// matchNavigationEcho reports whether event only echoes the reader's own caret
// placement. Any other caret or focus event in the foreground window is the
// user's, and ends the wait for echoes. Between a placement and its echo,
// Firefox also reports focus in a hidden window and on the page itself. Those
// say nothing about the caret; a click ends the wait through its own event.
func (adapter *Adapter) matchNavigationEcho(event Event, now time.Time) bool {
	id := event.Source.ID()
	bit := documentNavigationEchoBit(event, adapter.navigationCaretOffset, adapter.navigationSelectionOffsets)
	if adapter.navigationEcho[id]&bit != 0 {
		adapter.navigationEcho[id] &^= bit
		return true
	}
	if event.Type != CaretEvent && event.Type != FocusEvent && event.Type != FocusedStateEvent {
		return false
	}
	for _, earlier := range adapter.earlierNavigationEchoes {
		// Focus is not matched here: the user may Tab back to that object.
		bit := documentNavigationEchoBit(event, earlier.offset, earlier.selectionOffsets) & navigationCaretBits
		if earlier.ids[id]&bit != 0 && now.Before(earlier.until) {
			earlier.ids[id] &^= bit
			return true
		}
	}
	if !event.ForegroundMismatch && (event.Type == CaretEvent || !IsWebDocumentRole(event.Source.Role)) {
		adapter.clearNavigationEcho()
	}
	return false
}

func documentNavigationEchoBit(event Event, offset int, selectionOffsets map[int]bool) uint8 {
	switch event.Type {
	case FocusEvent:
		return 1
	case FocusedStateEvent:
		return 2
	case CaretEvent:
		// New native selection is user input, even if its endpoint happens
		// to match a previously requested caret or collapsed selection.
		if event.Source.TextCaretKnown && event.Source.SelectionEnd > event.Source.SelectionStart {
			return 0
		}
		if event.Detail1 == offset {
			return 4
		}
		if event.Source.TextCaretKnown && selectionOffsets[event.Detail1] {
			return 8
		}
	}
	return 0
}

// Chromium can echo a static text caret on its enclosing label/paragraph.
// Include only a single-child chain sharing the complete text offset domain.
// Composite parents have their own hypertext offsets and cannot be matched.
func documentCaretEchoAncestors(tree *AccessibleTree, reference ObjectReference) []ObjectID {
	var ids []ObjectID
	child, err := tree.Resolve(reference)
	if err != nil || child.CharacterCount <= 0 {
		return nil
	}
	for attempts := 0; attempts < maxTreeNodes; attempts++ {
		parent, ok, err := tree.Parent(reference)
		if err != nil || !ok {
			break
		}
		snapshot, err := tree.Resolve(parent)
		if err != nil || IsWebDocumentRole(snapshot.Role) || snapshot.Editable || snapshot.CharacterCount != child.CharacterCount {
			break
		}
		first, ok, err := tree.FirstChild(parent)
		if err != nil || !ok || first != reference {
			break
		}
		last, ok, err := tree.LastChild(parent)
		if err != nil || !ok || last != reference {
			break
		}
		ids = append(ids, parent.ID())
		reference, child = parent, snapshot
	}
	return ids
}
