// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"strings"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// maxItemSteps bounds one item move, so a huge or malformed tree can never
// keep the review worker busy.
const maxItemSteps = 4000

// Unnamed layout containers are not items: item navigation and touch
// exploration skip them, as TalkBack and VoiceOver do. Named ones, such as a
// named landmark or toolbar, are items.
var itemSkippedRoles = map[string]bool{
	"section": true, "panel": true, "landmark": true, "filler": true, "grouping": true,
	"layered pane": true, "scroll pane": true, "split pane": true, "viewport": true,
	"tool bar": true, "internal frame": true, "redundant object": true, "unknown": true,
}

// ItemSkips reports whether item navigation passes over an object.
func ItemSkips(snapshot atspi.Snapshot) bool {
	return itemSkippedRoles[snapshot.Role] && strings.TrimSpace(snapshot.Name) == ""
}

// topLevelLocked reports whether reference is a window: its parent is an
// application or it has no parent. Item navigation never leaves a window.
func (cursor *Cursor) topLevelLocked(reference atspi.ObjectReference) (bool, error) {
	parent, ok, err := cursor.tree.Parent(reference)
	if err != nil || !ok {
		return true, err
	}
	snapshot, err := cursor.tree.Resolve(parent)
	if err != nil {
		return true, err
	}
	return snapshot.Role == "application" || snapshot.Role == "desktop frame", nil
}

// adjacentLocked returns the next or previous object in reading order, which
// is a depth-first walk of the window.
func (cursor *Cursor) adjacentLocked(reference atspi.ObjectReference, forward bool) (atspi.ObjectReference, bool, error) {
	tree := cursor.tree
	if forward {
		if child, ok, err := tree.FirstChild(reference); err != nil || ok {
			return child, ok, err
		}
		for node, depth := reference, 0; depth < maxItemSteps; depth++ {
			top, err := cursor.topLevelLocked(node)
			if err != nil || top {
				return atspi.ObjectReference{}, false, err
			}
			if sibling, ok, err := tree.NextSibling(node); err != nil || ok {
				return sibling, ok, err
			}
			parent, ok, err := tree.Parent(node)
			if err != nil || !ok {
				return atspi.ObjectReference{}, false, err
			}
			node = parent
		}
		return atspi.ObjectReference{}, false, nil
	}
	top, err := cursor.topLevelLocked(reference)
	if err != nil || top {
		return atspi.ObjectReference{}, false, err
	}
	sibling, ok, err := tree.PreviousSibling(reference)
	if err != nil {
		return atspi.ObjectReference{}, false, err
	}
	if !ok {
		return tree.Parent(reference)
	}
	// The previous item is the last object inside the previous sibling.
	for node, depth := sibling, 0; depth < maxItemSteps; depth++ {
		child, ok, err := tree.LastChild(node)
		if err != nil {
			return atspi.ObjectReference{}, false, err
		}
		if !ok {
			return node, true, nil
		}
		node = child
	}
	return sibling, true, nil
}

// itemLocked finds the next or previous item, skipping unnamed containers.
func (cursor *Cursor) itemLocked(forward bool) (atspi.ObjectReference, bool, error) {
	current := cursor.current
	for step := 0; step < maxItemSteps; step++ {
		next, ok, err := cursor.adjacentLocked(current, forward)
		if err != nil || !ok {
			return atspi.ObjectReference{}, false, err
		}
		snapshot, err := cursor.tree.Resolve(next)
		if err != nil {
			return atspi.ObjectReference{}, false, err
		}
		if !ItemSkips(snapshot) {
			return next, true, nil
		}
		current = next
	}
	return atspi.ObjectReference{}, false, nil
}

// Set moves the cursor to an object in its tree without a focus change, for
// example the object a finger explored on the touch screen.
func (cursor *Cursor) Set(id atspi.ObjectID) error {
	cursor.mu.Lock()
	defer cursor.mu.Unlock()
	reference, err := cursor.tree.Reference(id)
	if err != nil {
		return err
	}
	if _, err := cursor.tree.Resolve(reference); err != nil {
		return err
	}
	cursor.setCurrentLocked(reference)
	return nil
}
