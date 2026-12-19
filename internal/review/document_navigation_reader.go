// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"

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
	// live skips text-settledness checks; see moveCaretLive.
	live bool
}

func (reader *navigationTextReader) validate(ctx context.Context, index int) error {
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
