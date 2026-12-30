// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"errors"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// ErrNotInContainer means no list, table, landmark or similar encloses the
// browse position.
var ErrNotInContainer = errors.New("browse position is not in a container")

// containerRole follows Orca's large containers. Plain sections are left out:
// they are generic, and stopping at each would make the keys useless.
func containerRole(role string) bool {
	switch role {
	case "article", "block quote", "description list", "form", "footer", "grouping", "header",
		"html container", "landmark", "log", "list", "marquee", "panel", "table", "tree", "tree table":
		return true
	}
	return false
}

// containerBoundary finds the first range of the nearest container, or the
// first range after it. Passing the end on purpose matches Orca and NVDA: the
// key skips a long list. last reports a container which ends the document.
func containerBoundary(doc atspi.DocumentSnapshot, ranges []caretRange, current int, command DocumentCaretCommand) (position int, last, ok bool) {
	container := -1
	for index, depth := current, 0; depth < 128; depth++ {
		node := doc.Nodes[index]
		if containerRole(node.Snapshot.Role) {
			container = index
			break
		}
		var found bool
		if index, found = doc.Index(node.Parent); !found {
			break
		}
	}
	if container < 0 {
		return 0, false, false
	}
	end := doc.SubtreeEnd(container)
	first, final := -1, -1
	// Ranges are in reading order, which can return to an enclosing text
	// object after the container, so node order alone cannot find the end.
	for index, item := range ranges {
		if item.index >= container && item.index <= end {
			if first < 0 {
				first = index
			}
			final = index
		}
	}
	if first < 0 {
		return 0, false, false
	}
	if command == CaretContainerStart {
		return first, false, true
	}
	return final + 1, final+1 >= len(ranges), true
}
