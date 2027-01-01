// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"strings"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// One move owns this wrapper. Validate the path before native reads so stale
// range lengths and omitted candidates trigger recovery without consuming a
// different object's text or advancing the retained cursor.
type navigationTextReader struct {
	DocumentCaretReader
	tree        *atspi.AccessibleTree
	document    atspi.DocumentSnapshot
	anchor      int
	readObjects []atspi.ObjectReference
	order       documentBranchOrderCheck
	// live skips text-settledness checks; see moveCaretLive.
	live bool
}

func (reader *navigationTextReader) validate(ctx context.Context, index int) error {
	if err := reader.order.validateExit(ctx, reader.document, reader.anchor, index); err != nil {
		return err
	}
	if err := reader.order.validate(ctx, reader.document, index); err != nil {
		return err
	}
	if reader.live {
		return reader.tree.ValidateDocumentCaretRangeLive(ctx, reader.document, reader.anchor, index)
	}
	return reader.tree.ValidateDocumentCaretRange(ctx, reader.document, reader.anchor, index)
}

func (reader *navigationTextReader) ReadDocumentCaret(ctx context.Context, object atspi.ObjectReference, offset int, unit atspi.DocumentCaretUnit) (atspi.DocumentCaretText, error) {
	index, found := reader.document.Index(object.ID())
	if !found || reader.document.Nodes[index].Reference != object {
		return atspi.DocumentCaretText{}, atspi.ErrStaleObject
	}
	if err := reader.validate(ctx, index); err != nil {
		return atspi.DocumentCaretText{}, err
	}
	text, err := reader.DocumentCaretReader.ReadDocumentCaret(ctx, object, offset, unit)
	if reader.live && errors.Is(err, atspi.ErrStaleText) {
		// The provider emptied this generated text since capture. Treat it as
		// empty so the move continues to the next readable text.
		return atspi.DocumentCaretText{}, nil
	}
	if err == nil {
		reader.readObjects = append(reader.readObjects, object)
	}
	return text, err
}

// ReadDocumentBounds checks an object like a text read does. Providers without
// bounds report no caret, which leaves the object out of lines of text.
func (reader *navigationTextReader) ReadDocumentBounds(ctx context.Context, object atspi.ObjectReference) (atspi.Rectangle, error) {
	source, ok := reader.DocumentCaretReader.(DocumentBoundsReader)
	if !ok {
		return atspi.Rectangle{}, atspi.ErrNoDocumentCaret
	}
	index, found := reader.document.Index(object.ID())
	if !found || reader.document.Nodes[index].Reference != object {
		return atspi.Rectangle{}, atspi.ErrStaleObject
	}
	if err := reader.validate(ctx, index); err != nil {
		return atspi.Rectangle{}, err
	}
	return source.ReadDocumentBounds(ctx, object)
}

func (reader *navigationTextReader) didRead(object atspi.ObjectReference) bool {
	for _, read := range reader.readObjects {
		if read == object {
			return true
		}
	}
	return false
}

// Character blocks belong to one word command and never survive an event or
// recapture. Native spelling and actual word boundaries still use normal reads.
type navigationCharacterReader struct {
	*navigationTextReader
	source DocumentCharacterReader
}

func (reader *navigationCharacterReader) ReadDocumentCharacters(ctx context.Context, object atspi.ObjectReference, offset int) (atspi.DocumentCaretText, error) {
	index, found := reader.document.Index(object.ID())
	if !found || reader.document.Nodes[index].Reference != object {
		return atspi.DocumentCaretText{}, atspi.ErrStaleObject
	}
	if err := reader.validate(ctx, index); err != nil {
		return atspi.DocumentCaretText{}, err
	}
	return reader.source.ReadDocumentCharacters(ctx, object, offset)
}

// Feed articles can be moved without an AT-SPI structural event. Check the
// provider's order around each feed branch visited by this command, once per
// branch. Lists and trees are also checked when navigation leaves their subtree.
type documentBranchOrderValidator interface {
	ValidateDocumentBranchOrder(context.Context, atspi.ObjectReference, atspi.ObjectReference) error
}

type documentBranchOrderCheck struct {
	validator documentBranchOrderValidator
	checked   map[atspi.ObjectReference]bool
}

func newDocumentBranchOrderCheck(validator documentBranchOrderValidator) documentBranchOrderCheck {
	return documentBranchOrderCheck{validator: validator, checked: make(map[atspi.ObjectReference]bool)}
}

// A scroller can load siblings without a structural event. Before leaving a
// captured list or tree, confirm its child count and the starting child's neighbors
// with the provider. Local moves retain the cache; each exited branch is
// checked at most once per command, through the existing bounded native probe.
// A destination of -1 means navigation exhausted the captured document.
func (check documentBranchOrderCheck) validateExit(ctx context.Context, doc atspi.DocumentSnapshot, from, to int) error {
	if check.validator == nil || from == to {
		return nil
	}
	child := doc.Nodes[from]
	for child.Parent.Valid() {
		parentIndex, ok := doc.Index(child.Parent)
		if !ok || to >= parentIndex && to <= doc.SubtreeEnd(parentIndex) {
			break
		}
		parent := doc.Nodes[parentIndex]
		if (parent.Snapshot.Role == "list" || parent.Snapshot.Role == "tree") && !check.checked[child.Reference] {
			if err := check.validator.ValidateDocumentBranchOrder(ctx, parent.Reference, child.Reference); err != nil {
				return err
			}
			check.checked[child.Reference] = true
		}
		child = parent
	}
	return nil
}

func (check documentBranchOrderCheck) validate(ctx context.Context, doc atspi.DocumentSnapshot, index int) error {
	if check.validator == nil {
		return nil
	}
	child := doc.Nodes[index]
	for child.Parent.Valid() {
		parent, ok := doc.Node(child.Parent)
		if !ok {
			break
		}
		if (parent.Snapshot.Role == "feed" || strings.Contains(" "+parent.Snapshot.XMLRoles+" ", " feed ")) && !check.checked[child.Reference] {
			if err := check.validator.ValidateDocumentBranchOrder(ctx, parent.Reference, child.Reference); err != nil {
				return err
			}
			check.checked[child.Reference] = true
		}
		child = parent
	}
	return nil
}
