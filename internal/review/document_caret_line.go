// Cthulhu screen reader.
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

// moveCaretLine handles line and document boundaries under the cursor lock
// held by MoveCaret. Text-unit movement has its separate traversal helper.
func moveCaretObjectLine(ctx context.Context, reader *visualLineReader, doc atspi.DocumentSnapshot, place *documentPlace, indices []caretRange, lookup *caretRangeLookup, current int, command DocumentCaretCommand) (DocumentCaretMove, error) {
	unit := atspi.DocumentCaretLine
	if command == CaretReadLine {
		unit = atspi.DocumentCaretLineRemainder
	}
	position, same := lookup.position(indices, current, place.offset)
	backwards := command == CaretPreviousLine || command == CaretDocumentEnd
	fromEndGap := command == CaretPreviousLine && place.atEndGap()
	if command == CaretDocumentStart {
		position = 0
	} else if command == CaretDocumentEnd || fromEndGap {
		position = len(indices) - 1
	}
	if fromEndGap {
		same = false
	}
	offset := place.offset
	if !same || command == CaretDocumentStart {
		offset = 0
	}
	if command == CaretDocumentEnd || fromEndGap {
		offset = indices[position].end - 1
	} else if backwards && !same {
		position--
		if position < 0 {
			return DocumentCaretMove{Position: documentPosition(doc, *place)}, nil
		}
		offset = indices[position].end - 1
	}
	initialPosition := position
	// Structural navigation already announced its target's whole line,
	// including embedded children such as a heading's link. A following
	// Down must leave that subtree, not descend into it and repeat the
	// announcement as a new line. The target's own first range still uses
	// the same-current logic below, so a long structural paragraph keeps
	// advancing line by line within its own text.
	structuralEnd := -1
	if place.origin == StructuralNavigation {
		structuralEnd = doc.SubtreeEnd(current)
	}
	advanced := false
	for attempts := 0; attempts < len(indices)+1; attempts++ {
		if position < 0 || position >= len(indices) {
			return DocumentCaretMove{Position: documentPosition(doc, *place)}, nil
		}
		if command == CaretNextLine && structuralEnd >= current &&
			indices[position].index >= current && indices[position].index <= structuralEnd &&
			!(position == initialPosition && indices[position].index == current) {
			position++
			offset = 0
			continue
		}
		node := doc.Nodes[indices[position].index]
		if namedLinkLabel(node.Snapshot) != "" && (command == CaretLineStart || command == CaretLineEnd) {
			offset = 0
			if command == CaretLineEnd {
				offset = caretTextCount(node.Snapshot) - 1
			}
			character, err := readCaretText(ctx, reader, node, offset, atspi.DocumentCaretCharacter)
			if err != nil {
				return DocumentCaretMove{}, err
			}
			place.object, place.offset, place.origin = node.Reference, offset, CaretNavigation
			return DocumentCaretMove{Position: documentPosition(doc, *place), Text: character.Text, Moved: true, Start: character.Start, End: character.End}, nil
		}
		if node.Snapshot.CharacterCount == 0 || wholeCaretNode(node.Snapshot) {
			if (command == CaretNextLine || command == CaretPreviousLine) && node.Reference == place.object && !fromEndGap {
				if backwards {
					position--
					if position >= 0 {
						offset = indices[position].end - 1
					}
				} else {
					position++
					offset = 0
				}
				continue
			}
			place.object, place.offset, place.origin = node.Reference, 0, CaretNavigation
			return DocumentCaretMove{Position: documentPosition(doc, *place), Moved: true}, nil
		}
		if offset < indices[position].start {
			offset = indices[position].start
		}
		if command == CaretReadLine && offset >= indices[position].end {
			position++
			offset = 0
			continue
		}
		if offset >= indices[position].end {
			offset = indices[position].end - 1
		}
		piece, readErr := reader.read(ctx, position, offset, unit)
		if readErr != nil && !errors.Is(readErr, atspi.ErrNoDocumentCaret) {
			return DocumentCaretMove{}, readErr
		}
		if readErr == nil && piece.End > piece.Start && readableCaretLine(node, piece) {
			nextOffset := offset
			sameCurrent := !advanced && (position == initialPosition && same ||
				place.origin == StructuralNavigation && position == initialPosition && indices[position].index >= current)
			switch command {
			case CaretNextLine:
				if sameCurrent {
					nextOffset = piece.End
					if nextOffset < piece.CharacterCount {
						piece, readErr = reader.read(ctx, position, nextOffset, unit)
						if readErr != nil {
							return DocumentCaretMove{}, readErr
						}
					} else {
						position++
						if position >= len(indices) {
							return DocumentCaretMove{Position: documentPosition(doc, *place)}, nil
						}
						offset = 0
						continue
					}
				}
				nextOffset = piece.Start
			case CaretPreviousLine:
				if sameCurrent {
					if piece.Start > indices[position].start {
						piece, readErr = reader.read(ctx, position, piece.Start-1, unit)
						if readErr != nil {
							return DocumentCaretMove{}, readErr
						}
					} else {
						position--
						if position < 0 {
							return DocumentCaretMove{Position: documentPosition(doc, *place)}, nil
						}
						offset = indices[position].end - 1
						continue
					}
				}
				nextOffset = piece.Start
			case CaretLineStart:
				nextOffset = piece.Start
			case CaretLineEnd, CaretDocumentEnd:
				nextOffset = max(piece.Start, piece.End-1)
			case CaretDocumentStart, CaretContainerStart, CaretContainerEnd:
				nextOffset = piece.Start
			}
			rowEnd := false
			if (command == CaretNextLine || command == CaretPreviousLine) && piece.End > piece.Start {
				if rowEnd, readErr = closesCaretRow(ctx, reader, doc, indices, position, piece); readErr != nil {
					return DocumentCaretMove{}, readErr
				}
			}
			if rowEnd || piece.End <= piece.Start || !readableCaretLine(node, piece) {
				if next, ok := blankCaretNeighbor(indices[position], piece, backwards); ok {
					offset, advanced = next, true
					attempts--
					continue
				}
				// An embedded-object placeholder is a container, not spoken text.
				if backwards {
					position--
					if position >= 0 {
						offset = indices[position].end - 1
					}
				} else {
					position++
					offset = 0
				}
				continue
			}
			spoken := piece.Text
			if command == CaretLineStart || command == CaretLineEnd {
				character, charErr := readCaretRange(ctx, reader, doc, indices[position], nextOffset, atspi.DocumentCaretCharacter)
				if charErr != nil {
					return DocumentCaretMove{}, charErr
				}
				spoken = character.Text
			}
			place.object = node.Reference
			place.offset = nextOffset
			place.origin = CaretNavigation
			return DocumentCaretMove{Position: documentPosition(doc, *place), Text: spoken, RawText: piece.RawText, Misspelled: piece.Misspelled, GrammarError: piece.GrammarError, Moved: true, Start: piece.Start, End: piece.End}, nil
		}
		if next, ok := blankCaretNeighbor(indices[position], piece, backwards); ok && readErr == nil {
			offset, advanced = next, true
			attempts--
			continue
		}
		if backwards {
			position--
			if position >= 0 {
				offset = indices[position].end - 1
			}
		} else {
			position++
			offset = 0
		}
	}
	return DocumentCaretMove{Position: documentPosition(doc, *place)}, nil
}

// blankCaretNeighbor returns the offset of the next line in the same range after
// a skipped blank one, so the text beside it is not skipped as well. It always
// moves on within the range, so a caller's loop ends.
func blankCaretNeighbor(item caretRange, piece atspi.DocumentCaretText, backwards bool) (int, bool) {
	if piece.End <= piece.Start || strings.TrimSpace(piece.Text) != "" || piece.Start < item.start || piece.End > item.end {
		return 0, false
	}
	if backwards {
		return piece.Start - 1, piece.Start > item.start
	}
	return piece.End, piece.End < item.end
}

// closesCaretRow reports whether blank text only ends a row that has other
// content, like a line break after words, and so is no row of its own. Editors
// and a blank table cell keep their stops.
func closesCaretRow(ctx context.Context, reader DocumentCaretReader, doc atspi.DocumentSnapshot, indices []caretRange, position int, piece atspi.DocumentCaretText) (bool, error) {
	item := indices[position]
	if strings.TrimSpace(piece.Text) != "" || position == 0 || piece.Start != item.start {
		return false, nil
	}
	cell, editable := caretCell(doc, item.index)
	if editable {
		return false, nil
	}
	if item.start > 0 {
		// Firefox keeps the break in the text of the block, after an embedded
		// object. The whole line then usually starts before this range.
		line, err := readCaretText(ctx, reader, doc.Nodes[item.index], piece.Start, atspi.DocumentCaretLine)
		if err != nil && !errors.Is(err, atspi.ErrNoDocumentCaret) {
			return false, err
		}
		if err == nil && line.Start < item.start {
			return true, nil
		}
	} else if doc.Nodes[item.index].Snapshot.Role != "static" {
		return false, nil
	}
	newline := strings.ContainsAny(piece.RawText+piece.Text, "\r\n")
	if !piece.Bounds.Valid() && !newline {
		// A collapsed space where a line wraps is not displayed at all.
		return piece.RawText != "", nil
	}
	// Chromium makes the break an object at the end of its row.
	previous := indices[position-1]
	if before, _ := caretCell(doc, previous.index); before != cell {
		return false, nil
	}
	line, err := readCaretText(ctx, reader, doc.Nodes[previous.index], max(previous.start, previous.end-1), atspi.DocumentCaretLine)
	if errors.Is(err, atspi.ErrNoDocumentCaret) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !piece.Bounds.Valid() {
		// Breaks between the parts of highlighted code have no position.
		return strings.TrimSpace(line.Text) != "" && !strings.HasSuffix(line.RawText, "\n"), nil
	}
	return besideRow(piece.Bounds, line.Bounds), nil
}

// caretCell returns the table cell around a node and whether the node is editable.
func caretCell(doc atspi.DocumentSnapshot, index int) (atspi.ObjectID, bool) {
	for known := true; known; index, known = doc.Index(doc.Nodes[index].Parent) {
		snapshot := doc.Nodes[index].Snapshot
		if snapshot.Editable {
			return atspi.ObjectID{}, true
		}
		switch snapshot.Role {
		case "table cell", "row header", "column header":
			return doc.Nodes[index].Reference.ID(), false
		}
		// Browsers do not give the cells of a layout table a cell role.
		if snapshot.HTMLTag == "td" || snapshot.HTMLTag == "th" {
			return doc.Nodes[index].Reference.ID(), false
		}
	}
	return atspi.ObjectID{}, false
}

// A hypertext container can expose layout whitespace between embedded controls
// (for example Firefox exposes newlines between an article's paragraphs).
// Those ranges must not become standalone stops using the container's name.
func readableCaretLine(node atspi.DocumentNode, piece atspi.DocumentCaretText) bool {
	text := strings.TrimSpace(piece.Text)
	if text == "\ufffc" {
		return false
	}
	if text == "" && len(node.Snapshot.TextChildren) != 0 && !node.Snapshot.Editable {
		switch node.Snapshot.Role {
		case "paragraph", "heading", "static", "text":
			return true
		default:
			return node.Snapshot.HTMLTag == "pre" || node.Snapshot.HTMLTag == "code"
		}
	}
	return true
}
