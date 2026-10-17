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
	place.recoveryParents = nil
	// Nodes are in provider preorder. Walking backwards follows the parent
	// chain in one scan, without rescanning all nodes for each ancestor.
	var parentID atspi.ObjectID
	plainText := false
	for index := len(doc.Nodes) - 1; index >= 0; index-- {
		node := doc.Nodes[index]
		if node.Reference == place.object {
			parentID, plainText = node.Parent, replacement_text_leaf(node)
			continue
		}
		if !parentID.Valid() || node.Reference.ID() != parentID {
			continue
		}
		if len(place.recoveryParents) == 0 && plainText && replacement_text_parent(node) {
			place.textParent = node.Reference
		}
		if node.Reference == place.document || len(place.recoveryParents) == 32 {
			break
		}
		place.recoveryParents = append(place.recoveryParents, node.Reference)
		parentID = node.Parent
	}
}

// Navigation may restart within a surviving container when a page replaces
// several text children at once. Never transfer offsets or use this fallback
// for actions, and never cross a document generation, hidden or editable area.
func survivingDocumentParent(doc atspi.DocumentSnapshot, saved documentPlace) (atspi.DocumentNode, bool) {
	if saved.document != doc.Context.TopLevel {
		return atspi.DocumentNode{}, false
	}
	for _, parent := range saved.recoveryParents {
		for _, node := range doc.Nodes {
			if node.Reference == parent && !node.Hidden && !node.ParentEditable &&
				!node.Snapshot.Editable && !node.Snapshot.Focusable && !node.Snapshot.SupportsClick &&
				!atspi.IsWebDocumentRole(node.Snapshot.Role) {
				return node, true
			}
		}
	}
	return atspi.DocumentNode{}, false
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
