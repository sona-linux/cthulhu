// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import "git.stormux.org/storm/cthulhu/internal/atspi"

// Orca recovers removed caret contexts from the surviving parent. Here the
// bounded case is one plain text leaf between the same adjacent siblings.
// Retain its parent and two generation-checked boundary references. When a
// ticking page recreates every child at once, those boundaries retire too;
// the child's index and the parent's child count, checked against the same
// generation-checked parent, then distinguish recreation from insertion.
// Labels alone still cannot establish the old reading position, and neither
// recovery is ever used for activation.
func rememberTextParent(doc atspi.DocumentSnapshot, place *documentPlace) {
	place.textParent = atspi.ObjectReference{}
	place.textPrevious, place.textNext = atspi.ObjectReference{}, atspi.ObjectReference{}
	place.textChildIndex, place.textChildCount = 0, 0
	place.parent = atspi.ObjectReference{}
	place.parentPrevious, place.parentNext = atspi.ObjectReference{}, atspi.ObjectReference{}
	place.parentChildIndex, place.parentChildCount = 0, 0
	place.parentChildRole = ""
	place.recoveryParents = nil
	place.replicaSteps = nil
	node, ok := doc.Node(place.object.ID())
	if !ok || node.Reference != place.object {
		return
	}
	place.parentChildRole = node.Snapshot.Role
	plainText := replacementTextLeaf(node)
	firstParent := true
	child := node
	for parentID := node.Parent; parentID.Valid(); {
		parent, ok := doc.Node(parentID)
		if !ok {
			break
		}
		if firstParent {
			firstParent = false
			rememberChildSlot(doc, place, parent, &place.parent, &place.parentPrevious, &place.parentNext,
				&place.parentChildIndex, &place.parentChildCount)
		}
		if len(place.recoveryParents) == 0 && plainText &&
			(replacementTextParent(parent) || documentRootTextParent(parent, place.document)) {
			place.textParent = parent.Reference
			for childIndex, id := range parent.Children {
				if id != place.object.ID() {
					continue
				}
				place.textChildIndex, place.textChildCount = childIndex, len(parent.Children)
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
					place.textChildIndex, place.textChildCount = 0, 0
				}
				break
			}
		}
		if parent.Reference == place.document || len(place.recoveryParents) == 32 {
			break
		}
		// A missing slot ends the replica path; ancestors above it keep only
		// the surviving-parent fallback.
		step, ok := replicaSlot(parent, child)
		place.recoveryParents = append(place.recoveryParents, parent.Reference)
		if ok && len(place.replicaSteps) == len(place.recoveryParents)-1 {
			place.replicaSteps = append(place.replicaSteps, step)
		}
		child = parent
		parentID = parent.Parent
	}
}

type replicaStep struct {
	index, count int
	role         string
	name         string
	characters   int
}

func replicaSlot(parent, child atspi.DocumentNode) (replicaStep, bool) {
	for index, id := range parent.Children {
		if id == child.Reference.ID() {
			return replicaStep{index: index, count: len(parent.Children), role: child.Snapshot.Role,
				name: child.Snapshot.Name, characters: child.Snapshot.CharacterCount}, true
		}
	}
	return replicaStep{}, false
}

// nearestSurvivingParent is the closest saved ancestor still present in doc
// under the same generation.
func nearestSurvivingParent(doc atspi.DocumentSnapshot, saved documentPlace) (atspi.ObjectReference, bool) {
	if saved.document != doc.Context.TopLevel {
		return atspi.ObjectReference{}, false
	}
	for _, parent := range saved.recoveryParents {
		if node, ok := doc.Node(parent.ID()); ok && node.Reference == parent {
			return parent, true
		}
	}
	return atspi.ObjectReference{}, false
}

// replicatedDocumentNode handles a page rebuilding a whole branch, such as a
// chat client re-rendering its latest turn, where every reference near the
// reading position retires at once. The one-level rules above need a
// surviving parent or sibling, so this applies only when the nearest
// survivor is at least two levels up. It follows the saved slots down from
// that survivor: every level must keep its child count and role, and the
// final object its role, non-empty name and length. Native focus, editable
// content and password fields are never inherited. Like the other
// replacement recoveries this is a reading position only; activation
// refuses a place whose saved object no longer resolves.
func replicatedDocumentNode(doc atspi.DocumentSnapshot, saved documentPlace) (atspi.DocumentNode, bool) {
	leaf := replicaStep{}
	if len(saved.replicaSteps) != 0 {
		leaf = saved.replicaSteps[0]
	}
	if saved.document != doc.Context.TopLevel || saved.origin == NativeNavigation || leaf.name == "" {
		return atspi.DocumentNode{}, false
	}
	for level, parent := range saved.recoveryParents {
		if level >= len(saved.replicaSteps) {
			return atspi.DocumentNode{}, false
		}
		node, ok := doc.Node(parent.ID())
		if !ok || node.Reference != parent {
			continue
		}
		if level == 0 {
			return atspi.DocumentNode{}, false
		}
		for depth := level; depth >= 0; depth-- {
			step := saved.replicaSteps[depth]
			if len(node.Children) != step.count || step.index >= len(node.Children) {
				return atspi.DocumentNode{}, false
			}
			next, ok := doc.Node(node.Children[step.index])
			if !ok || next.Hidden || next.ParentEditable || next.Snapshot.Editable ||
				next.Snapshot.Role == "password text" || next.Snapshot.Role != step.role {
				return atspi.DocumentNode{}, false
			}
			node = next
		}
		if node.Snapshot.Name != leaf.name || node.Snapshot.CharacterCount != leaf.characters {
			return atspi.DocumentNode{}, false
		}
		return node, true
	}
	return atspi.DocumentNode{}, false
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

func replacementTextNode(doc atspi.DocumentSnapshot, saved documentPlace) (atspi.DocumentNode, string, bool) {
	if saved.document != doc.Context.TopLevel || !saved.textParent.Valid() || saved.origin != CaretNavigation {
		return atspi.DocumentNode{}, "", false
	}
	byID := make(map[atspi.ObjectID]*atspi.DocumentNode, len(doc.Nodes))
	for index := range doc.Nodes {
		node := &doc.Nodes[index]
		byID[node.Reference.ID()] = node
	}
	for _, parent := range doc.Nodes {
		rootParent := documentRootTextParent(parent, saved.document)
		if parent.Reference != saved.textParent || !replacementTextParent(parent) && !rootParent {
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
			// Directly under the document root, only a surviving neighbor
			// proves the slot; a lone child of the page proves nothing.
			if rootParent && !saved.textPrevious.Valid() && !saved.textNext.Valid() {
				continue
			}
			if previous == saved.textPrevious && next == saved.textNext && child != nil && replacementTextLeaf(*child) {
				return *child, "replaced-text-child", true
			}
		}
		if rootParent {
			// The page's top-level children are the whole page: an index
			// there identifies nothing, so the recreation path is excluded.
			return atspi.DocumentNode{}, "", false
		}
		// Every sibling reference retired together: the page recreated the
		// parent's children in place. Same child count and index under the
		// same generation-checked parent is the same navigation line. A
		// changed count stays ambiguous and falls back to the parent, as
		// does any saved sibling that still lives: a reorder or a single
		// replaced neighbor is a structural change, not a recreation.
		siblingsRetired := true
		for _, sibling := range []atspi.ObjectReference{saved.textPrevious, saved.textNext} {
			if !sibling.Valid() {
				continue
			}
			if node, ok := byID[sibling.ID()]; ok && node.Reference == sibling {
				siblingsRetired = false
			}
		}
		if siblingsRetired && saved.textChildCount > 0 && len(parent.Children) == saved.textChildCount &&
			saved.textChildIndex >= 0 && saved.textChildIndex < len(parent.Children) {
			if child := byID[parent.Children[saved.textChildIndex]]; child != nil && replacementTextLeaf(*child) {
				return *child, "replaced-text-child-index", true
			}
		}
		return atspi.DocumentNode{}, "", false
	}
	return atspi.DocumentNode{}, "", false
}

// rememberChildSlot records a child's slot under its immediate parent:
// the generation-checked parent, adjacent sibling references, and index
// and count. Any unresolved boundary clears the slot; indices alone are
// never enough evidence on their own.
func rememberChildSlot(doc atspi.DocumentSnapshot, place *documentPlace, parent atspi.DocumentNode,
	slotParent, slotPrevious, slotNext *atspi.ObjectReference, slotIndex, slotCount *int) {
	for childIndex, id := range parent.Children {
		if id != place.object.ID() {
			continue
		}
		*slotParent = parent.Reference
		*slotIndex, *slotCount = childIndex, len(parent.Children)
		if childIndex > 0 {
			if sibling, ok := doc.Node(parent.Children[childIndex-1]); ok {
				*slotPrevious = sibling.Reference
			}
		}
		if childIndex+1 < len(parent.Children) {
			if sibling, ok := doc.Node(parent.Children[childIndex+1]); ok {
				*slotNext = sibling.Reference
			}
		}
		if childIndex > 0 && !slotPrevious.Valid() || childIndex+1 < len(parent.Children) && !slotNext.Valid() {
			*slotParent = atspi.ObjectReference{}
			*slotIndex, *slotCount = 0, 0
		}
		return
	}
}

// replacementChildNode generalizes the replaced-text-child recovery to
// any child (recreated button rows, containers) under the same bounded
// evidence: either the generation-checked sibling boundaries still match,
// or every sibling retired together with the child count unchanged, so
// the same index under the same surviving parent is the recreation. Orca
// recovers removed children the same way (parent plus removed index);
// activation never uses this fallback.
func replacementChildNode(doc atspi.DocumentSnapshot, saved documentPlace) (atspi.DocumentNode, string, bool) {
	if saved.document != doc.Context.TopLevel || !saved.parent.Valid() || saved.origin == NativeNavigation {
		return atspi.DocumentNode{}, "", false
	}
	// Plain text leaves keep their stricter replacement rules above; the
	// generic slot must not widen them for the same parent.
	if saved.textParent.Valid() && saved.parent == saved.textParent {
		return atspi.DocumentNode{}, "", false
	}
	byID := make(map[atspi.ObjectID]*atspi.DocumentNode, len(doc.Nodes))
	for index := range doc.Nodes {
		node := &doc.Nodes[index]
		byID[node.Reference.ID()] = node
	}
	parent, ok := doc.Node(saved.parent.ID())
	// The document root itself is never a bounded recovery parent: its
	// children are the whole page, so an index there identifies nothing.
	if !ok || parent.Reference != saved.parent || parent.Reference == saved.document ||
		atspi.IsWebDocumentRole(parent.Snapshot.Role) || len(parent.Children) == 0 ||
		parent.Hidden || parent.ParentEditable || parent.Snapshot.Editable ||
		parent.Snapshot.Focusable || parent.Snapshot.SupportsClick {
		return atspi.DocumentNode{}, "", false
	}
	usable := func(child *atspi.DocumentNode) bool {
		return child != nil && !child.Hidden && !child.ParentEditable && !child.Snapshot.Editable &&
			child.Snapshot.Role != "password text" &&
			saved.parentChildRole != "" && child.Snapshot.Role == saved.parentChildRole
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
		// Boundary evidence needs at least one saved boundary: with neither
		// sibling retained (a sole child) every sole child would match.
		if child := byID[id]; (saved.parentPrevious.Valid() || saved.parentNext.Valid()) &&
			previous == saved.parentPrevious && next == saved.parentNext && usable(child) {
			return *child, "replaced-child", true
		}
	}
	// The index path needs positive evidence of recreation: at least one
	// saved sibling, and every saved sibling actually retired. A sole child
	// has no siblings to retire, so its index alone proves nothing.
	savedSiblings, retiredSiblings := 0, 0
	for _, sibling := range []atspi.ObjectReference{saved.parentPrevious, saved.parentNext} {
		if !sibling.Valid() {
			continue
		}
		savedSiblings++
		if node, ok := byID[sibling.ID()]; !ok || node.Reference != sibling {
			retiredSiblings++
		}
	}
	if savedSiblings > 0 && retiredSiblings == savedSiblings && saved.parentChildCount > 0 && len(parent.Children) == saved.parentChildCount &&
		saved.parentChildIndex >= 0 && saved.parentChildIndex < len(parent.Children) {
		if child := byID[parent.Children[saved.parentChildIndex]]; usable(child) {
			return *child, "replaced-child-index", true
		}
	}
	return atspi.DocumentNode{}, "", false
}

func replacementTextParent(node atspi.DocumentNode) bool {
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

// documentRootTextParent reports a document root that can anchor the
// replacement of a plain text child through its surviving sibling boundaries.
// Chromium exposes text outside any element block, such as text directly in
// the body, as children of the document itself.
func documentRootTextParent(node atspi.DocumentNode, document atspi.ObjectReference) bool {
	return node.Reference == document && len(node.Children) != 0 && !node.Hidden &&
		!node.ParentEditable && !node.Snapshot.Editable
}

func replacementTextLeaf(node atspi.DocumentNode) bool {
	return len(node.Children) == 0 && !node.Hidden && !node.ParentEditable &&
		!node.Snapshot.Editable && !node.Snapshot.Focusable && !node.Snapshot.SupportsClick &&
		!node.Snapshot.ExplicitName && node.Snapshot.CharacterCount > 0 &&
		(node.Snapshot.Role == "static" || node.Snapshot.Role == "text")
}
