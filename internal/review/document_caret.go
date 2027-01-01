// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// DocumentCaretCommand follows Python Cthulhu's browse caret key families.
type DocumentCaretCommand uint8

const (
	CaretNextCharacter DocumentCaretCommand = iota + 1
	CaretPreviousCharacter
	CaretNextWord
	CaretPreviousWord
	CaretNextLine
	CaretPreviousLine
	CaretLineStart
	CaretLineEnd
	CaretDocumentStart
	CaretDocumentEnd
	CaretReadLine
	CaretContainerStart
	CaretContainerEnd
	TableLeft
	TableRight
	TableUp
	TableDown
	TableFirst
	TableLast
	TableRowStart
	TableRowEnd
	TableColumnTop
	TableColumnBottom
	TableReadRow
	TableReadColumn
)

func (command DocumentCaretCommand) valid() bool {
	return command >= CaretNextCharacter && command <= TableReadColumn
}

func (command DocumentCaretCommand) String() string {
	names := [...]string{"invalid", "next-character", "previous-character",
		"next-word", "previous-word", "next-line", "previous-line", "line-start",
		"line-end", "document-start", "document-end", "read-line", "container-start",
		"container-end", "table-left", "table-right", "table-up", "table-down", "table-first", "table-last",
		"table-row-start", "table-row-end", "table-column-top", "table-column-bottom", "table-read-row", "table-read-column"}
	if !command.valid() {
		return names[0]
	}
	return names[command]
}

type DocumentCaretReader interface {
	ReadDocumentCaret(context.Context, atspi.ObjectReference, int, atspi.DocumentCaretUnit) (atspi.DocumentCaretText, error)
}

type DocumentCharacterReader interface {
	ReadDocumentCharacters(context.Context, atspi.ObjectReference, int) (atspi.DocumentCaretText, error)
}

// DocumentBoundsReader reports where an object of the document is now.
type DocumentBoundsReader interface {
	ReadDocumentBounds(context.Context, atspi.ObjectReference) (atspi.Rectangle, error)
}

type DocumentCaretMove struct {
	Position     DocumentPosition
	Text         string
	RawText      string
	Misspelled   bool
	GrammarError bool
	// Line retains each object's native range for an assembled visual line.
	Line                     *atspi.DocumentLine
	TablePrefix, TableSuffix string

	TableRowHeader, TableColumnHeader string

	Moved bool
	// Text range used for this move, in Unicode character offsets. Named
	// links use accessible-label offsets rather than native text offsets.
	Start, End int
}

// MoveCaret advances the independent browse position using AT-SPI text units
// or accessible-label units for explicitly named links.
// It does not depend on Chromium's retained native caret. A stale captured
// document is reported to the worker for one bounded refresh.
func (cursor *DocumentCursor) MoveCaret(ctx context.Context, reader DocumentCaretReader, command DocumentCaretCommand) (DocumentCaretMove, error) {
	return cursor.moveCaret(ctx, reader, command, false)
}

// moveCaretLive is the final attempt after a fresh capture was immediately
// marked changed again. See atspi.ValidateDocumentCaretRangeLive.
func (cursor *DocumentCursor) moveCaretLive(ctx context.Context, reader DocumentCaretReader, command DocumentCaretCommand) (DocumentCaretMove, error) {
	return cursor.moveCaret(ctx, reader, command, true)
}

func (cursor *DocumentCursor) moveCaret(ctx context.Context, reader DocumentCaretReader, command DocumentCaretCommand, live bool) (DocumentCaretMove, error) {
	if !command.valid() || reader == nil {
		return DocumentCaretMove{}, ErrInvalidDirection
	}
	cursor.mu.Lock()
	defer cursor.mu.Unlock()
	if !cursor.active.Valid() || len(cursor.places) == 0 {
		return DocumentCaretMove{}, ErrNoCurrent
	}
	saved := &cursor.places[len(cursor.places)-1]
	next := *saved
	place := &next
	doc, err := cursor.tree.NavigationDocument(ctx, place.object)
	if err != nil {
		return DocumentCaretMove{}, err
	}
	if doc.Context.TopLevel != place.document {
		return DocumentCaretMove{}, atspi.ErrStaleObject
	}
	current, found := doc.Index(place.object.ID())
	if !found || doc.Nodes[current].Reference != place.object {
		return DocumentCaretMove{}, atspi.ErrStaleObject
	}
	validateCaret := cursor.tree.ValidateDocumentCaretRange
	if live {
		validateCaret = cursor.tree.ValidateDocumentCaretRangeLive
	}
	if err := validateCaret(ctx, doc, current, current); err != nil {
		return DocumentCaretMove{}, err
	}
	validator, _ := reader.(documentBranchOrderValidator)
	order := newDocumentBranchOrderCheck(validator)
	if err := order.validate(ctx, doc, current); err != nil {
		return DocumentCaretMove{}, err
	}
	if command >= TableLeft {
		movement, err := cursor.moveTable(ctx, doc, place, command)
		if err == nil && movement.Moved {
			next.confirmPosition(doc)
			*saved = next
		}
		return movement, err
	}
	place.tableCell = atspi.ObjectID{}
	if !doc.SameContent(cursor.caretDocument) {
		cursor.caretDocument = doc
		cursor.caretRanges = caretNodeRanges(doc.Nodes)
		cursor.caretLookup = newCaretRangeLookup(cursor.caretRanges, len(doc.Nodes))
		cursor.lineLayout = newLineLayout(doc.Nodes, cursor.caretRanges)
	}
	indices := cursor.caretRanges
	if len(indices) == 0 {
		// No captured range exists to read live, so staleness here is the
		// only signal that text appeared after capture. Strict validation
		// runs once and forces one recapture instead of reporting empty.
		if err := cursor.tree.ValidateDocumentRange(ctx, doc, 0, len(doc.Nodes)-1); err != nil && !live {
			return DocumentCaretMove{}, err
		}
		return DocumentCaretMove{Position: documentPosition(doc, *place)}, nil
	}
	if index, ok := returnedTextChild(doc, place, indices, cursor.caretLookup, current); ok {
		current = index
	}
	// from is where line reading starts; current stays the position left behind,
	// which stale checks must still cover.
	from := current
	if command == CaretContainerStart || command == CaretContainerEnd {
		position, last, ok := containerBoundary(doc, indices, current, command)
		if !ok {
			return DocumentCaretMove{Position: documentPosition(doc, *saved)}, ErrNotInContainer
		}
		if last {
			command = CaretDocumentEnd
		} else {
			target := indices[position]
			from = target.index
			place.object, place.offset, place.origin = doc.Nodes[target.index].Reference, target.start, CaretNavigation
			place.gapAfter, place.gapAnchor = atspi.ObjectReference{}, atspi.ObjectReference{}
		}
	} else if place.atEndGap() {
		switch command {
		case CaretNextLine, CaretNextWord, CaretNextCharacter, CaretReadLine:
			if err := order.validateExit(ctx, doc, current, -1); err != nil {
				return DocumentCaretMove{}, err
			}
			if err := validateCaret(ctx, doc, current, len(doc.Nodes)-1); err != nil {
				return DocumentCaretMove{}, err
			}
			return DocumentCaretMove{Position: documentPosition(doc, *saved)}, nil
		case CaretPreviousWord, CaretPreviousCharacter:
			last := indices[len(indices)-1]
			current, from = last.index, last.index
			place.offset, place.origin = last.end, CaretNavigation
		}
	} else if command == CaretNextLine || command == CaretNextWord || command == CaretNextCharacter || command == CaretReadLine {
		// From the gap a removed object left, read the first text after
		// its earlier neighbor rather than step past the later one.
		if start, ok := gapForwardBoundary(doc, *place); ok {
			place.object, place.offset, place.origin = doc.Nodes[start].Reference, 0, CaretNavigation
			if positions := cursor.caretLookup.objects[start]; len(positions) > 0 {
				place.offset = indices[positions[len(positions)-1]].end
			}
			current, from = start, start
			if command == CaretReadLine {
				command = CaretNextLine
			}
		}
	}
	var movement DocumentCaretMove
	navigationReader := &navigationTextReader{DocumentCaretReader: reader, tree: cursor.tree, document: doc, anchor: current, live: live, order: order}
	reader = navigationReader
	if characters, ok := navigationReader.DocumentCaretReader.(DocumentCharacterReader); ok {
		reader = &navigationCharacterReader{navigationTextReader: navigationReader, source: characters}
	}
	switch command {
	case CaretNextWord, CaretPreviousWord, CaretNextCharacter, CaretPreviousCharacter:
		movement, err = moveCaretText(ctx, reader, doc, place, indices, cursor.caretLookup, current,
			command == CaretPreviousWord || command == CaretPreviousCharacter,
			command == CaretNextWord || command == CaretPreviousWord)
	default:
		movement, err = moveCaretLine(ctx, reader, cursor.tree, doc, place, indices, cursor.caretLookup, from, command, cursor.lineLayout)
		if err == nil && !movement.Moved && command == CaretContainerEnd {
			// Nothing readable follows the container.
			movement, err = moveCaretLine(ctx, reader, cursor.tree, doc, place, indices, cursor.caretLookup, from, CaretDocumentEnd, cursor.lineLayout)
		}
	}
	if err == nil && movement.Moved {
		target, found := doc.Index(place.object.ID())
		if !found {
			return DocumentCaretMove{}, atspi.ErrStaleObject
		}
		// Successful text already belongs to this move even if the provider
		// removes its ancestor immediately afterwards. Repeating that move
		// during recovery would skip the line. Synthetic whole-object stops
		// still need validation because they bypass the native text reader.
		if !navigationReader.didRead(place.object) {
			if err := navigationReader.validate(ctx, target); err != nil {
				return DocumentCaretMove{}, err
			}
		}
		place.confirmPosition(doc)
		*saved = next
	} else if err == nil {
		if saved.gapAnchor.Valid() {
			movement.Position = documentPosition(doc, *saved)
		}
		// A directional move can exhaust the captured list without reaching
		// another readable object. Check the provider before reporting a boundary.
		switch command {
		case CaretNextLine, CaretPreviousLine, CaretNextWord, CaretPreviousWord, CaretNextCharacter, CaretPreviousCharacter, CaretReadLine:
			if err := order.validateExit(ctx, doc, current, -1); err != nil {
				return DocumentCaretMove{}, err
			}
		}
		// Reaching a boundary must not silently skip newly readable text in a
		// dirty object which had no caret range in the captured view.
		boundary := len(doc.Nodes) - 1
		if command == CaretPreviousCharacter || command == CaretPreviousWord || command == CaretPreviousLine || command == CaretDocumentStart {
			boundary = 0
		}
		// Strict here, unlike the live-read paths above: this check exists
		// precisely to catch insertions past the boundary, which tolerant
		// validation would wave through. It runs once at the boundary, so
		// ticking pages cannot turn it into a recapture loop.
		if live {
			// Text past the boundary is changing faster than it can be
			// captured; the live reads above already found nothing to read.
		} else if err := cursor.tree.ValidateDocumentRange(ctx, doc, current, boundary); err != nil {
			return DocumentCaretMove{}, err
		}
	}
	return movement, err
}
