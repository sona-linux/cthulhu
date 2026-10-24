// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import "git.stormux.org/storm/cthulhu/internal/atspi"

// Orca recovers removed caret contexts from the surviving parent. Here the
// bounded case is one plain text leaf between the same adjacent siblings.
// Retain only its parent and two generation-checked boundary references;
// labels and child indices alone cannot establish the old reading position.
func remember_text_parent(doc atspi.DocumentSnapshot, place *documentPlace) {
	place.textParent = atspi.ObjectReference{}
	place.textPrevious, place.textNext = atspi.ObjectReference{}, atspi.ObjectReference{}
	place.recoveryParents = nil
	node, ok := doc.Node(place.object.ID())
	if !ok || node.Reference != place.object {
		return
	}
	plainText := replacement_text_leaf(node)
	for parentID := node.Parent; parentID.Valid(); {
		parent, ok := doc.Node(parentID)
		if !ok {
			break
		}
		if len(place.recoveryParents) == 0 && plainText && replacement_text_parent(parent) {
			place.textParent = parent.Reference
			for childIndex, id := range parent.Children {
				if id != place.object.ID() {
					continue
				}
				if childIndex > 0 {
					if sibling, ok := doc.Node(parent.Children[childIndex-1]); ok {
						place.textPrevious = sibling.Reference
					}
				}
				if childIndex+1 < len(parent.Children) {
					if sibling, ok := doc.Node(parent.Children[childIndex+1]); ok {
						place.textNext = sibling.Reference
					}
				}
				if childIndex > 0 && !place.textPrevious.Valid() || childIndex+1 < len(parent.Children) && !place.textNext.Valid() {
					place.textParent = atspi.ObjectReference{}
				}
				break
			}
		}
		if parent.Reference == place.document || len(place.recoveryParents) == 32 {
			break
		}
		place.recoveryParents = append(place.recoveryParents, parent.Reference)
		parentID = parent.Parent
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
	byID := make(map[atspi.ObjectID]*atspi.DocumentNode, len(doc.Nodes))
	for index := range doc.Nodes {
		node := &doc.Nodes[index]
		byID[node.Reference.ID()] = node
	}
	for _, parent := range doc.Nodes {
		if parent.Reference != saved.textParent || !replacement_text_parent(parent) {
			continue
		}
		for index, id := range parent.Children {
			var previous, next atspi.ObjectReference
			if index > 0 {
				sibling := byID[parent.Children[index-1]]
				if sibling == nil {
					continue
				}
				previous = sibling.Reference
			}
			if index+1 < len(parent.Children) {
				sibling := byID[parent.Children[index+1]]
				if sibling == nil {
					continue
				}
				next = sibling.Reference
			}
			child := byID[id]
			if previous == saved.textPrevious && next == saved.textNext && child != nil && replacement_text_leaf(*child) {
				return *child, true
			}
		}
	}
	return atspi.DocumentNode{}, false
}

func replacement_text_parent(node atspi.DocumentNode) bool {
	if len(node.Children) == 0 || node.Hidden || node.ParentEditable || node.Snapshot.Editable {
		return false
	}
	// Ordinary links retain their native text children. CSS-generated text
	// (including ::before) can be recreated when its native caret is placed.
	// Recover only navigation within the same surviving link and sibling
	// boundaries. Activation still checks the saved target before SyncFocus.
	if node.Snapshot.Role == "link" {
		return !node.Snapshot.ExplicitName
	}
	return !node.Snapshot.Focusable && !node.Snapshot.SupportsClick &&
		(node.Snapshot.Role == "paragraph" || node.Snapshot.Role == "heading" || node.Snapshot.Role == "section")
}

func replacement_text_leaf(node atspi.DocumentNode) bool {
	return len(node.Children) == 0 && !node.Hidden && !node.ParentEditable &&
		!node.Snapshot.Editable && !node.Snapshot.Focusable && !node.Snapshot.SupportsClick &&
		!node.Snapshot.ExplicitName && node.Snapshot.CharacterCount > 0 &&
		(node.Snapshot.Role == "static" || node.Snapshot.Role == "text")
}
