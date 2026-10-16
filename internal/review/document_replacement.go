// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import "git.stormux.org/storm/cthulhu/internal/atspi"

// Orca recovers removed caret contexts from the surviving parent. Here the
// bounded case is one plain text leaf under the same paragraph or heading.
// Multiple children, interactive containers and replaced parent/document
// generations cannot establish that the old offset still belongs here.
func remember_text_parent(doc atspi.DocumentSnapshot, place *documentPlace) {
	place.textParent = atspi.ObjectReference{}
	for _, parent := range doc.Nodes {
		if !replacement_text_parent(parent) || parent.Children[0] != place.object.ID() {
			continue
		}
		for _, child := range doc.Nodes {
			if child.Reference == place.object && replacement_text_leaf(child) {
				place.textParent = parent.Reference
				return
			}
		}
	}
}

func replacement_text_node(doc atspi.DocumentSnapshot, saved documentPlace) (atspi.DocumentNode, bool) {
	if saved.document != doc.Context.TopLevel || !saved.textParent.Valid() || saved.origin != CaretNavigation {
		return atspi.DocumentNode{}, false
	}
	for _, parent := range doc.Nodes {
		if parent.Reference != saved.textParent || !replacement_text_parent(parent) {
			continue
		}
		for _, child := range doc.Nodes {
			if child.Reference.ID() == parent.Children[0] && replacement_text_leaf(child) {
				return child, true
			}
		}
	}
	return atspi.DocumentNode{}, false
}

func replacement_text_parent(node atspi.DocumentNode) bool {
	return len(node.Children) == 1 && !node.Hidden && !node.ParentEditable &&
		!node.Snapshot.Editable && !node.Snapshot.Focusable && !node.Snapshot.SupportsClick &&
		(node.Snapshot.Role == "paragraph" || node.Snapshot.Role == "heading")
}

func replacement_text_leaf(node atspi.DocumentNode) bool {
	return len(node.Children) == 0 && !node.Hidden && !node.ParentEditable &&
		!node.Snapshot.Editable && !node.Snapshot.Focusable && !node.Snapshot.SupportsClick &&
		!node.Snapshot.ExplicitName && node.Snapshot.CharacterCount > 0 &&
		(node.Snapshot.Role == "static" || node.Snapshot.Role == "text")
}
