// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"context"
	"fmt"
)

// Owned by AccessibleTree under its mutex. Published data is immutable and can
// outlive a replacement; ValidateDocumentRange rejects retired views. Dirty
// flags stay in treeEntry, so an unrelated invalidation need not rebuild this.
type documentData struct {
	nodes   []DocumentNode
	indices map[ObjectID]int
	ends    []int
	rows    map[ObjectID][]ObjectReference
	// validRevision is the tree revision at the last full validation.
	validRevision uint64
	validated     bool
}

func newDocumentData(nodes []DocumentNode) *documentData {
	data := &documentData{nodes: nodes, indices: make(map[ObjectID]int, len(nodes)), ends: make([]int, len(nodes))}
	for index, node := range nodes {
		data.indices[node.Reference.ID()] = index
		data.ends[index] = index
	}
	for index := len(nodes) - 1; index > 0; index-- {
		parent := data.indices[nodes[index].Parent]
		data.ends[parent] = max(data.ends[parent], data.ends[index])
	}
	return data
}

// SameContent identifies a shared immutable view, not merely matching object
// paths. A replacement with surviving identities still has different content.
func (document DocumentSnapshot) SameContent(other DocumentSnapshot) bool {
	return document.data != nil && document.data == other.data
}

func (document DocumentSnapshot) Index(id ObjectID) (int, bool) {
	if document.data != nil {
		index, ok := document.data.indices[id]
		return index, ok
	}
	for index, node := range document.Nodes {
		if node.Reference.ID() == id {
			return index, true
		}
	}
	return 0, false
}

func (document DocumentSnapshot) Node(id ObjectID) (DocumentNode, bool) {
	index, ok := document.Index(id)
	if !ok {
		return DocumentNode{}, false
	}
	return document.Nodes[index], true
}

func (document DocumentSnapshot) SubtreeEnd(index int) int {
	if document.data != nil {
		return document.data.ends[index]
	}
	end := index
	for next := index + 1; next < len(document.Nodes); next++ {
		parent, ok := document.Index(document.Nodes[next].Parent)
		if !ok || parent < index {
			break
		}
		end = next
	}
	return end
}

// documentEntryErrorTolerating optionally ignores text, geometry, and
// child-order staleness. Caret movement reads text and line bounds live
// from the provider and generation-checks every endpoint, so captured
// staleness of those cannot make its result wrong: at worst a just-inserted
// sibling is skipped until the next capture. Identity and semantics are
// checked either way.
func documentEntryErrorTolerating(entry treeEntry, tolerateText bool) error {
	switch {
	case entry.snapshotInvalid:
		return ErrStaleSnapshot
	case entry.childrenInvalid && !tolerateText:
		return ErrIncompleteTree
	case entry.textInvalid && !tolerateText:
		return fmt.Errorf("%w: text of %s %s changed", ErrStaleText, entry.snapshot.Role, entry.snapshot.Path)
	case entry.geometryInvalid && !tolerateText:
		return ErrStaleGeometry
	}
	return nil
}

// ValidateDocumentRange checks traversed objects, including skipped/hidden
// candidates, before committing a move. Ancestor metadata always matters;
// ancestor child order matters when crossing objects. A character move within
// one live leaf therefore survives insertions elsewhere in its parent.
func (tree *AccessibleTree) ValidateDocumentRange(ctx context.Context, document DocumentSnapshot, from, to int) error {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	return tree.validateDocumentRangeLocked(ctx, document, from, to)
}

// ValidateDocumentCaretRange is ValidateDocumentRange for caret movement,
// whose text and line bounds are read live from the provider during the
// move. Text and geometry staleness along the path therefore does not force
// a recapture first; on constantly ticking pages some traversed counter is
// always mid-update. Child-order staleness is tolerated on endpoints with intact child lists and
// on containers that hold the starting point, but not on an object the move
// enters or steps over: its unknown children could hold text the move would
// skip. ValidateDocumentCaretRangeLive tolerates order changes when the old
// child list is still available. Endpoints remain
// generation-checked, and structural navigation keeps strict validation.
func (tree *AccessibleTree) ValidateDocumentCaretRange(ctx context.Context, document DocumentSnapshot, from, to int) error {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	return tree.validateDocumentPathLocked(ctx, document, from, to, from != to, true)
}

// ValidateDocumentCaretRangeLive is the last resort after a fresh capture
// is already marked changed again: a page rewriting text on every frame. It
// keeps identity and semantic checks but no longer requires settled text or
// hypertext offsets; the move reads every endpoint live from the provider.
// Refusing to move at all would strand the reader on such a page.
func (tree *AccessibleTree) ValidateDocumentCaretRangeLive(ctx context.Context, document DocumentSnapshot, from, to int) error {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	return tree.validateDocumentPathLocked(ctx, document, from, to, false, true)
}

// ValidateDocumentOrder also checks ancestor child order when a structural
// search or a document-boundary jump will leave its current object.
func (tree *AccessibleTree) ValidateDocumentOrder(ctx context.Context, document DocumentSnapshot, index int) error {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	return tree.validateDocumentPathLocked(ctx, document, index, index, true, false)
}

func (tree *AccessibleTree) validateDocumentRangeLocked(ctx context.Context, document DocumentSnapshot, from, to int) error {
	return tree.validateDocumentPathLocked(ctx, document, from, to, from != to, false)
}

func (tree *AccessibleTree) validateDocumentPathLocked(ctx context.Context, document DocumentSnapshot, from, to int, requireOrder, tolerateText bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if document.data == nil || tree.documents[document.Context.TopLevel.ID()] != document.data {
		return ErrStaleObject
	}
	if from < 0 || to < 0 || from >= len(document.Nodes) || to >= len(document.Nodes) {
		return ErrStaleObject
	}
	// Ancestor checks depend only on the ancestor and this call's flags, and
	// any failure returns immediately. Once an ancestor passes, its own
	// ancestors have passed too, so later nodes sharing it can stop there.
	var validatedAncestors map[ObjectID]struct{}
	if from != to {
		validatedAncestors = make(map[ObjectID]struct{})
	}
	for index := min(from, to); index <= max(from, to); index++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		node := document.Nodes[index]
		entry, err := tree.resolveLocked(node.Reference)
		if err != nil {
			return err
		}
		if err := documentEntryErrorTolerating(entry, tolerateText); err != nil {
			return err
		}
		crossed := index != from && index != to
		lostChildren := entry.childrenTrimmed && len(entry.children) == 0 && index < max(from, to)
		if tolerateText && entry.childrenInvalid && (crossed && (requireOrder || len(entry.children) == 0) || lostChildren) {
			// A caret move may step over text that changed, but never over
			// a container whose children are unknown: a feed whose posts were
			// all replaced has none in this view, and crossing it would skip
			// every post. The live fallback, which runs only after a fresh
			// capture is already changed again, tolerates unsettled order only
			// when the captured child list still exists.
			return fmt.Errorf("%w: children of %s %s changed", ErrIncompleteTree, entry.snapshot.Role, entry.snapshot.Path)
		}
		if err := tree.validateDocumentRowLocked(document, node.Reference.ID(), tolerateText); err != nil {
			return err
		}
		for entry.hasParent {
			if _, done := validatedAncestors[entry.parent]; done {
				break
			}
			ancestorID := entry.parent
			entry = tree.nodes[ancestorID]
			if entry.snapshotInvalid {
				return ErrStaleSnapshot
			}
			if entry.geometryInvalid && !tolerateText {
				return ErrStaleGeometry
			}
			if requireOrder && !tolerateText && entry.childrenInvalid {
				return ErrIncompleteTree
			}
			// Hypertext ranges interleave parent-owned text with embedded
			// children. An insertion can change those ranges without changing
			// the accessible child list. Refresh before crossing objects, while
			// allowing movement within an unchanged child to remain local.
			// Even caret movement keeps this check: captured embedded-object
			// offsets decide which ranges exist, so tolerating a hypertext
			// insertion would silently skip the inserted text.
			if requireOrder && entry.textInvalid && len(entry.snapshot.TextChildren) != 0 {
				return fmt.Errorf("%w: hypertext of %s %s changed", ErrStaleText, entry.snapshot.Role, ancestorID.Path)
			}
			if err := tree.validateDocumentRowLocked(document, entry.snapshot.ID(), tolerateText); err != nil {
				return err
			}
			if validatedAncestors != nil {
				validatedAncestors[ancestorID] = struct{}{}
			}
		}
	}
	return nil
}

func (tree *AccessibleTree) validateDocumentRowLocked(document DocumentSnapshot, id ObjectID, tolerateText bool) error {
	for _, reference := range document.data.rows[id] {
		entry, err := tree.resolveLocked(reference)
		if err != nil {
			return err
		}
		if err := documentEntryErrorTolerating(entry, tolerateText); err != nil {
			return err
		}
	}
	return nil
}
