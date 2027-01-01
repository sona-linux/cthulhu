// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import "git.stormux.org/storm/cthulhu/internal/atspi"

func (place *documentPlace) confirmPosition(doc atspi.DocumentSnapshot) {
	place.readingOnly = false
	place.gapAfter, place.gapAnchor = atspi.ObjectReference{}, atspi.ObjectReference{}
	place.readText = atspi.ObjectReference{}
	if node, ok := doc.Node(place.object.ID()); ok && place.origin == CaretNavigation && plainTextContainer(node) {
		place.readText = place.object
	}
	rememberTextParent(doc, place)
}

// plainTextContainer reports a paragraph-like object captured while its text
// child was missing, so its own text was the only text to read.
func plainTextContainer(node atspi.DocumentNode) bool {
	switch node.Snapshot.Role {
	case "paragraph", "heading", "section":
		return len(node.Children) == 0 && !node.Hidden && !node.ParentEditable && !node.Snapshot.Editable &&
			node.Snapshot.CharacterCount > 0
	}
	return false
}

// returnedTextChild finds the same reading position after a paragraph read as
// plain text gets its text children back. Without it, those children look
// like the next line and the current line is read again.
func returnedTextChild(doc atspi.DocumentSnapshot, place *documentPlace, ranges []caretRange, lookup *caretRangeLookup, current int) (int, bool) {
	if place.origin != CaretNavigation || !place.readText.Valid() || place.readText != place.object || len(lookup.objects[current]) != 0 {
		return current, false
	}
	end, offset, found := doc.SubtreeEnd(current), place.offset, false
	for position := lookup.after[current]; position < len(ranges); position++ {
		item := ranges[position]
		if item.index <= current || item.index > end || !replacementTextLeaf(doc.Nodes[item.index]) {
			break
		}
		// The parent's offsets run through its text children in order.
		count := item.end - item.start
		place.object, place.offset = doc.Nodes[item.index].Reference, item.start+min(offset, count)
		current, found = item.index, true
		if offset < count {
			break
		}
		offset -= count
	}
	return current, found
}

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
	place.recoveryNeighbors = nil
	node, ok := doc.Node(place.object.ID())
	if !ok || node.Reference != place.object || node.ParentEditable || node.Snapshot.Editable || node.Snapshot.Role == "password text" {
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
		if len(place.recoveryParents) == 32 {
			break
		}
		// A missing slot ends the replica path; ancestors above it keep only
		// the surviving-parent fallback.
		step, ok := replicaSlot(parent, child)
		place.recoveryParents = append(place.recoveryParents, parent.Reference)
		place.recoveryNeighbors = append(place.recoveryNeighbors, slotNeighbors(doc, parent, step, ok))
		if ok && len(place.replicaSteps) == len(place.recoveryParents)-1 {
			place.replicaSteps = append(place.replicaSteps, step)
		}
		if parent.Reference == place.document {
			break
		}
		child = parent
		parentID = parent.Parent
	}
}

// recoveryNeighbors are the generation-checked siblings of one child on the
// saved path, either of which may be missing.
type recoveryNeighbors struct {
	previous, next atspi.ObjectReference
}

func slotNeighbors(doc atspi.DocumentSnapshot, parent atspi.DocumentNode, step replicaStep, found bool) recoveryNeighbors {
	neighbors := recoveryNeighbors{}
	if !found {
		return neighbors
	}
	if step.index > 0 {
		if sibling, ok := doc.Node(parent.Children[step.index-1]); ok {
			neighbors.previous = sibling.Reference
		}
	}
	if step.index+1 < len(parent.Children) {
		if sibling, ok := doc.Node(parent.Children[step.index+1]); ok {
			neighbors.next = sibling.Reference
		}
	}
	return neighbors
}

// gapNeighbor resolves a saved neighbor that is still a visible child of
// the same surviving parent, under the same generation.
func gapNeighbor(doc atspi.DocumentSnapshot, neighbor atspi.ObjectReference, parent atspi.ObjectID) (int, bool) {
	if !neighbor.Valid() {
		return 0, false
	}
	index, found := doc.Index(neighbor.ID())
	if !found || doc.Nodes[index].Reference != neighbor || doc.Nodes[index].Parent != parent || doc.Nodes[index].Hidden {
		return 0, false
	}
	return index, true
}

// removedObjectGap recovers a reading position whose object was removed
// with no replacement found: a post deleted from a feed, say. The gap it
// left lies between the last verified neighbors of the removed child under
// the nearest surviving ancestor. It returns the earlier neighbor, when
// verified, and the object the gap ends at. Neighbors whose order changed
// are ambiguous; the caller then keeps the surviving-parent fallback. A gap
// at the end of the document uses the earlier neighbor as both references. Like the other recoveries this
// is a reading position only, never an action target.
func removedObjectGap(doc atspi.DocumentSnapshot, saved documentPlace) (atspi.ObjectReference, atspi.DocumentNode, bool) {
	if saved.document != doc.Context.TopLevel || saved.origin == NativeNavigation {
		return atspi.ObjectReference{}, atspi.DocumentNode{}, false
	}
	for level, parent := range saved.recoveryParents {
		survivor, found := doc.Node(parent.ID())
		if !found || survivor.Reference != parent {
			continue
		}
		if level >= len(saved.recoveryNeighbors) || survivor.Hidden || survivor.ParentEditable ||
			survivor.Snapshot.Editable || parent != saved.document && (survivor.Snapshot.Focusable || survivor.Snapshot.SupportsClick) {
			break
		}
		neighbors := saved.recoveryNeighbors[level]
		previous, hasPrevious := gapNeighbor(doc, neighbors.previous, parent.ID())
		next, hasNext := gapNeighbor(doc, neighbors.next, parent.ID())
		switch {
		case hasPrevious && hasNext && previous < next:
			return doc.Nodes[previous].Reference, doc.Nodes[next], true
		case hasPrevious && hasNext:
			// Reordered: neither side is a proven boundary any more.
		case hasNext:
			if level < len(saved.replicaSteps) && saved.replicaSteps[level].index == 0 {
				return survivor.Reference, doc.Nodes[next], true
			}
			return atspi.ObjectReference{}, doc.Nodes[next], true
		case hasPrevious:
			end := doc.SubtreeEnd(previous) + 1
			if end == len(doc.Nodes) {
				return doc.Nodes[previous].Reference, doc.Nodes[previous], true
			}
			if !doc.Nodes[end].Hidden {
				return doc.Nodes[previous].Reference, doc.Nodes[end], true
			}
		}
		break
	}
	return atspi.ObjectReference{}, atspi.DocumentNode{}, false
}

func (place documentPlace) atEndGap() bool {
	return place.gapAnchor.Valid() && place.gapAnchor == place.object && place.gapAnchor == place.gapAfter
}

// gapForwardBoundary is the node a forward move starts after when the place
// still sits in the gap a removed object left: the end of the earlier
// neighbor's subtree, or the node just before the gap's anchor. Text
// inserted into the gap since then is read, not skipped.
func gapForwardBoundary(doc atspi.DocumentSnapshot, place documentPlace) (int, bool) {
	if !place.gapAnchor.Valid() || place.gapAnchor != place.object || place.offset != 0 {
		return 0, false
	}
	anchor, found := doc.Index(place.gapAnchor.ID())
	if !found || doc.Nodes[anchor].Reference != place.gapAnchor {
		return 0, false
	}
	if place.atEndGap() {
		return doc.SubtreeEnd(anchor), true
	}
	start := anchor - 1
	if place.gapAfter.Valid() {
		previous, found := doc.Index(place.gapAfter.ID())
		if !found || doc.Nodes[previous].Reference != place.gapAfter {
			return 0, false
		}
		if doc.Nodes[anchor].Parent == place.gapAfter.ID() {
			start = previous
		} else {
			start = doc.SubtreeEnd(previous)
		}
	}
	if start < 0 || start >= anchor {
		return 0, false
	}
	return start, true
}

type replicaStep struct {
	index, count int
	role         string
	name         string
	characters   int
	textDigest   [32]byte
}

func replicaSlot(parent, child atspi.DocumentNode) (replicaStep, bool) {
	for index, id := range parent.Children {
		if id == child.Reference.ID() {
			return replicaStep{index: index, count: len(parent.Children), role: child.Snapshot.Role,
				name: child.Snapshot.Name, characters: child.Snapshot.CharacterCount, textDigest: child.Snapshot.DocumentTextDigest}, true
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
// final object its role, length and either its name or bounded text digest. Native focus, editable
// content and password fields are never inherited. Like the other
// replacement recoveries this is a reading position only; activation
// refuses a place whose saved object no longer resolves.
func replicatedDocumentNode(doc atspi.DocumentSnapshot, saved documentPlace) (atspi.DocumentNode, bool) {
	leaf := replicaStep{}
	if len(saved.replicaSteps) != 0 {
		leaf = saved.replicaSteps[0]
	}
	if saved.document != doc.Context.TopLevel || saved.origin == NativeNavigation || leaf.name == "" && leaf.textDigest == ([32]byte{}) {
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
		if level == 0 || parent == saved.document && replicaBetweenNeighbors(doc, node, saved, level) < 0 {
			return atspi.DocumentNode{}, false
		}
		for depth := level; depth >= 0; depth-- {
			step := saved.replicaSteps[depth]
			index := step.index
			if depth == level {
				// Surviving sibling boundaries take precedence over the old
				// index even if simultaneous insertions and removals left the
				// child count unchanged.
				neighbors := saved.recoveryNeighbors[level]
				_, hasPrevious := gapNeighbor(doc, neighbors.previous, node.Reference.ID())
				_, hasNext := gapNeighbor(doc, neighbors.next, node.Reference.ID())
				if hasPrevious && hasNext {
					index = replicaBetweenNeighbors(doc, node, saved, level)
				} else if hasPrevious || hasNext {
					// A single surviving boundary is sufficient only for the
					// original edge slot, whose other boundary was the edge.
					if len(node.Children) != step.count || step.index >= len(node.Children) ||
						hasPrevious && (neighbors.next.Valid() || step.index == 0 || node.Children[step.index-1] != neighbors.previous.ID()) ||
						hasNext && (neighbors.previous.Valid() || step.index+1 >= len(node.Children) || node.Children[step.index+1] != neighbors.next.ID()) {
						return atspi.DocumentNode{}, false
					}
				} else if len(node.Children) != step.count {
					return atspi.DocumentNode{}, false
				}
			} else if len(node.Children) != step.count {
				return atspi.DocumentNode{}, false
			}
			if index < 0 || index >= len(node.Children) {
				return atspi.DocumentNode{}, false
			}
			next, ok := doc.Node(node.Children[index])
			if !ok || next.Hidden || next.ParentEditable || next.Snapshot.Editable ||
				next.Snapshot.Role == "password text" || next.Snapshot.Role != step.role {
				return atspi.DocumentNode{}, false
			}
			node = next
		}
		if node.Snapshot.Name != leaf.name || node.Snapshot.CharacterCount != leaf.characters ||
			leaf.name == "" && node.Snapshot.DocumentTextDigest != leaf.textDigest {
			return atspi.DocumentNode{}, false
		}
		return node, true
	}
	return atspi.DocumentNode{}, false
}

// replicaBetweenNeighbors finds the single child of parent that lies between
// the saved neighbors of the path child at level, both of which must still
// be its children under the same generation. It returns -1 otherwise.
func replicaBetweenNeighbors(doc atspi.DocumentSnapshot, parent atspi.DocumentNode, saved documentPlace, level int) int {
	if level >= len(saved.recoveryNeighbors) {
		return -1
	}
	neighbors := saved.recoveryNeighbors[level]
	if !neighbors.previous.Valid() || !neighbors.next.Valid() {
		return -1
	}
	for index := 1; index+1 < len(parent.Children); index++ {
		if parent.Children[index-1] != neighbors.previous.ID() || parent.Children[index+1] != neighbors.next.ID() {
			continue
		}
		previous, previousOK := doc.Node(neighbors.previous.ID())
		next, nextOK := doc.Node(neighbors.next.ID())
		if previousOK && nextOK && previous.Reference == neighbors.previous && next.Reference == neighbors.next {
			return index
		}
		return -1
	}
	return -1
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

// partialTextParent reports a surviving text parent captured while the page was
// replacing its text: it lost children, and those left hold less text than it
// reports. Falling back to such a parent would read it again from its start.
func partialTextParent(doc atspi.DocumentSnapshot, saved documentPlace) bool {
	if saved.origin != CaretNavigation || !saved.textParent.Valid() || saved.textParent == saved.document {
		return false
	}
	parent, ok := doc.Node(saved.textParent.ID())
	if !ok || parent.Reference != saved.textParent || len(parent.Children) >= saved.textChildCount {
		return false
	}
	characters := 0
	for _, id := range parent.Children {
		child, ok := doc.Node(id)
		if !ok || !replacementTextLeaf(child) {
			return false
		}
		characters += child.Snapshot.CharacterCount
	}
	return characters < parent.Snapshot.CharacterCount
}

func (cursor *DocumentCursor) setAwaitText(enabled bool) {
	cursor.mu.Lock()
	defer cursor.mu.Unlock()
	cursor.awaitText = enabled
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
