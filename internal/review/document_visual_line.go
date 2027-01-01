// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// A visual line is temporary move-owned data. The retained cursor always uses
// an actual object's native offset, never an offset in the joined string.
type visualLinePart struct {
	index int
	text  atspi.DocumentCaretText
	// space reports that the page shows a space before this part which neither
	// part's text has. cut reports a part of a native row.
	space, cut bool
}

// visualLineReader reads the lines of one captured document for a single move.
type visualLineReader struct {
	DocumentCaretReader
	doc    atspi.DocumentSnapshot
	ranges []caretRange
	layout *lineLayout
	cache  map[visualLineKey]atspi.DocumentCaretText
	waited bool
	// first is the first displayed row read, which tells whether the page
	// scrolled since. rowsRead counts all of them.
	first    visualLineKey
	rowsRead int
}

func newVisualLineReader(source DocumentCaretReader, doc atspi.DocumentSnapshot, ranges []caretRange, layout *lineLayout) *visualLineReader {
	return &visualLineReader{DocumentCaretReader: source, doc: doc, ranges: ranges, layout: layout, cache: make(map[visualLineKey]atspi.DocumentCaretText)}
}

type visualLineKey struct {
	object atspi.ObjectReference
	offset int
	unit   atspi.DocumentCaretUnit
}

func (reader *visualLineReader) ReadDocumentCaret(ctx context.Context, object atspi.ObjectReference, offset int, unit atspi.DocumentCaretUnit) (atspi.DocumentCaretText, error) {
	if err := ctx.Err(); err != nil {
		return atspi.DocumentCaretText{}, err
	}
	key := visualLineKey{object, offset, unit}
	if text, ok := reader.cache[key]; ok {
		return text, nil
	}
	text, err := reader.DocumentCaretReader.ReadDocumentCaret(ctx, object, offset, unit)
	if err == nil {
		reader.cache[key] = text
		if unit == atspi.DocumentCaretLine && text.Bounds.Valid() {
			if reader.rowsRead == 0 {
				reader.first = key
			}
			reader.rowsRead++
		}
	}
	return text, err
}

// forget drops everything read, for reading it again.
func (reader *visualLineReader) forget() {
	clear(reader.cache)
	reader.first, reader.rowsRead = visualLineKey{}, 0
}

// steady runs a reading of a line, and runs it again if the page scrolled
// meanwhile. A browser scrolls some time after the cursor moved. Rows measured
// before and after that do not line up, so part of a line would be skipped.
func (reader *visualLineReader) steady(ctx context.Context, read func() error) error {
	for attempt := 1; ; attempt++ {
		err := read()
		if err != nil || attempt == steadyAttempts || !reader.scrolled(ctx) {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(layoutDelay):
		}
		reader.forget()
	}
}

// scrolled reports whether the first row read has moved on the screen since.
func (reader *visualLineReader) scrolled(ctx context.Context) bool {
	if reader.rowsRead < 2 {
		return false
	}
	before, found := reader.cache[reader.first]
	now, err := reader.DocumentCaretReader.ReadDocumentCaret(ctx, reader.first.object, reader.first.offset, reader.first.unit)
	return found && err == nil && now.Bounds != before.Bounds
}

func moveCaretLine(ctx context.Context, source DocumentCaretReader, tree *atspi.AccessibleTree, doc atspi.DocumentSnapshot, place *documentPlace, indices []caretRange, lookup *caretRangeLookup, current int, command DocumentCaretCommand, layout *lineLayout) (DocumentCaretMove, error) {
	reader := newVisualLineReader(source, doc, indices, layout)
	start := *place
	var movement DocumentCaretMove
	err := reader.steady(ctx, func() (err error) {
		*place = start
		movement, err = moveCaretVisualLine(ctx, reader, tree, doc, place, indices, lookup, current, command)
		return err
	})
	return movement, err
}

func moveCaretVisualLine(ctx context.Context, reader *visualLineReader, tree *atspi.AccessibleTree, doc atspi.DocumentSnapshot, place *documentPlace, indices []caretRange, lookup *caretRangeLookup, current int, command DocumentCaretCommand) (DocumentCaretMove, error) {
	next := *place
	// Move beyond the entire current line, even when character/word movement
	// left the cursor in a middle fragment or structural navigation chose its
	// heading container. The object-local mover still handles empty controls.
	if (command == CaretNextLine || command == CaretPreviousLine) && !place.atEndGap() {
		position := lookup.containing(indices, current, place.offset)
		if place.origin == StructuralNavigation && lookup.after[current] < len(indices) && (position < 0 || lookup.after[current] < position) {
			position = lookup.after[current]
		}
		if position >= 0 {
			parts, err := collectVisualLine(ctx, reader, position, place.offset, true)
			if err != nil {
				return DocumentCaretMove{}, err
			}
			if len(parts) > 1 {
				part := parts[0]
				if command == CaretNextLine {
					part = parts[len(parts)-1]
				}
				next.object, next.offset, next.origin = doc.Nodes[part.index].Reference, part.text.Start, CaretNavigation
				current = part.index
			}
		}
	}
	movement, err := moveCaretObjectLine(ctx, reader, doc, &next, indices, lookup, current, command)
	if err != nil || !movement.Moved {
		if err == nil {
			movement.Position = documentPosition(doc, *place)
		}
		return movement, err
	}
	nextIndex, _ := doc.Index(next.object.ID())
	position := lookup.containing(indices, nextIndex, next.offset)
	if position >= 0 {
		parts, err := collectVisualLine(ctx, reader, position, next.offset, command != CaretReadLine && command != CaretContainerStart && command != CaretContainerEnd)
		if err != nil {
			return DocumentCaretMove{}, err
		}
		// Braille shows the native row at the cursor unless it gets the line.
		if len(parts) > 1 || len(parts) == 1 && parts[0].cut {
			part := parts[0]
			if command == CaretLineEnd || command == CaretDocumentEnd {
				part = parts[len(parts)-1]
			}
			next.object, next.offset = doc.Nodes[part.index].Reference, part.text.Start
			if command == CaretLineEnd || command == CaretDocumentEnd {
				next.offset = part.text.End - 1
			}
			movement.Start, movement.End = part.text.Start, part.text.End
			line, raw, misspelled := assembleVisualLine(tree, doc, parts)
			movement.Line, movement.RawText, movement.Misspelled = &line, raw, movement.Misspelled || misspelled
			for _, content := range line.Contents {
				movement.GrammarError = movement.GrammarError || content.Snapshot.GrammarError
			}
			movement.Text = strings.Join(strings.Fields(movement.RawText), " ")
			if (command == CaretLineStart || command == CaretLineEnd) && doc.Nodes[part.index].Snapshot.Role == "image" {
				// An image has no characters; its name stands for it.
				movement.Text = ""
			} else if command == CaretLineStart || command == CaretLineEnd {
				character, err := reader.ReadDocumentCaret(ctx, next.object, next.offset, atspi.DocumentCaretCharacter)
				if err != nil {
					return DocumentCaretMove{}, err
				}
				movement.Text = character.Text
			}
			movement.Position = documentPosition(doc, next)
		}
	}
	*place = next
	return movement, nil
}

// Retain semantic boundaries even if unrelated blocks have matching y values.
// Links and same-row list items inherit their surrounding block. Headings,
// paragraphs and table cells remain separate; grid items retain their boundaries.
// The block that opens a list item shares the line of the item's bullet or number.
func visualLineOwners(nodes []atspi.DocumentNode) map[int]atspi.ObjectID {
	owners := make(map[int]atspi.ObjectID, len(nodes))
	byID := make(map[atspi.ObjectID]atspi.ObjectID, len(nodes))
	displays := make(map[atspi.ObjectID]string, len(nodes))
	expanded := expandedCaretContainers(nodes)
	markedBlock := -1
	inCode := make(map[atspi.ObjectID]bool)
	for index, node := range nodes {
		owner := byID[node.Parent]
		snapshot := node.Snapshot
		displays[node.Reference.ID()] = snapshot.Display
		switch snapshot.Role {
		case "paragraph", "heading", "list", "table cell", "row header", "column header", "document web", "document frame", "embedded":
			owner = node.Reference.ID()
		case "list item":
			if strings.Contains(displays[node.Parent], "grid") {
				owner = node.Reference.ID()
			}
			// Nodes are in document order, so the block directly follows the
			// marker, or its item where the marker is the item's own text.
			block := index + 1
			if listMarker(nodes, block) {
				block++
			} else if !markerText(snapshot) {
				block = len(nodes)
			}
			if opensListItem(nodes, block, node.Reference.ID()) {
				markedBlock = block
				owner = node.Reference.ID()
			}
		}
		// Chromium makes sections of bold, italic and cited words. Their
		// display decides, as in NVDA: inline ones belong to the sentence
		// around them. Inline code does too, as in Orca; chat answers are full
		// of it, and reading "Run" and then the command splits one line in two.
		// Clickable ones keep their own stop, so each can be activated.
		code := snapshot.HTMLTag == "code" || strings.Contains(" "+snapshot.XMLRoles+" ", " code ")
		if snapshot.Role == "section" && snapshot.HTMLTag != "span" && (!inlineDisplay(snapshot) || snapshot.SupportsClick && !code) {
			owner = node.Reference.ID()
		}
		if index == markedBlock {
			owner = byID[node.Parent]
			if opensListItem(nodes, index+1, node.Reference.ID()) {
				markedBlock = index + 1
			}
		}
		codeBlock := snapshot.HTMLTag == "pre" || code && !inlineDisplay(snapshot)
		if parent, known := byID[node.Parent]; expanded[node.Reference.ID()] && !codeBlock && !(known && !parent.Valid()) {
			// A named clickable that holds links or fields (a social media
			// post, for example) is one stop for its label, but its contents
			// are read as ordinary text. Keep the label out of every line and
			// bound its contents as a block, so a mention link inside a post
			// joins the rest of its sentence instead of being read in pieces.
			byID[node.Reference.ID()] = node.Reference.ID()
			owners[index] = atspi.ObjectID{}
			continue
		}
		if inCode[node.Parent] {
			inCode[node.Reference.ID()] = true
			if codeBlock {
				owner = byID[node.Parent]
			}
		} else if codeBlock {
			// Code never shares a line with text around it, but the colored
			// parts of one code line belong together.
			inCode[node.Reference.ID()] = true
			owner = node.Reference.ID()
		}
		if snapshot.Editable || wholeCaretNode(snapshot) || snapshot.Role == "password text" {
			// Exclude the whole subtree.
			owner = atspi.ObjectID{}
			byID[node.Reference.ID()] = owner
			owners[index] = owner
			continue
		}
		// An excluded ancestor must stay excluded through nested blocks.
		if parent, known := byID[node.Parent]; known && !parent.Valid() {
			owner = atspi.ObjectID{}
		}
		byID[node.Reference.ID()] = owner
		owners[index] = owner
	}
	return owners
}

// listMarker reports whether a node is the bullet or number that starts its list
// item, generated by the browser or written by the page.
func listMarker(nodes []atspi.DocumentNode, index int) bool {
	if index < 1 || index >= len(nodes) {
		return false
	}
	item, marker := nodes[index-1], nodes[index].Snapshot
	if nodes[index].Parent != item.Reference.ID() || item.Snapshot.Role != "list item" || marker.Role != "static" {
		return false
	}
	if marker.HTMLTag == "::marker" {
		return true
	}
	text := strings.TrimSpace(marker.Name)
	if symbol, size := utf8.DecodeRuneInString(text); size > 0 && size == len(text) {
		return !unicode.IsLetter(symbol) && !unicode.IsDigit(symbol)
	}
	number := strings.TrimRight(text, ".)")
	return number != "" && len(number) == len(text)-1 && strings.Trim(number, "0123456789") == ""
}

// markerText reports whether an item holds its marker as its own text before its
// first child, as in Firefox. Other text there ends above a following block, so
// the bounds of a line keep it apart.
func markerText(item atspi.Snapshot) bool {
	return item.Role == "list item" && item.Display == "list-item" && len(item.TextChildren) > 0 && item.TextChildren[0].Offset > 0
}

// lineRows reads a range's rows and whether it is a list marker.
func (reader *visualLineReader) lineRows(ctx context.Context, position, offset int) ([]lineRow, bool, error) {
	rows, err := reader.rows(ctx, position, offset)
	item := reader.ranges[position]
	if err != nil || listMarker(reader.doc.Nodes, item.index) {
		return rows, err == nil, err
	}
	snapshot := reader.doc.Nodes[item.index].Snapshot
	if item.start != 0 || !markerText(snapshot) || item.end != snapshot.TextChildren[0].Offset {
		return rows, false, nil
	}
	// The line's bounds cover every row of the item's blocks, and the marker is
	// on the first one. Keep a strip at the top, shorter than any row of text.
	rows[0].Bounds.Height = min(rows[0].Bounds.Height, 10)
	return rows, true, nil
}

// opensListItem reports whether a node is a block of text directly inside parent.
func opensListItem(nodes []atspi.DocumentNode, index int, parent atspi.ObjectID) bool {
	if index >= len(nodes) || nodes[index].Parent != parent {
		return false
	}
	switch nodes[index].Snapshot.Role {
	case "paragraph", "heading", "section":
		return true
	}
	return false
}

// inlineDisplay reports a provider-declared inline CSS display. An unknown
// display keeps the conservative block treatment.
func inlineDisplay(snapshot atspi.Snapshot) bool {
	return strings.HasPrefix(snapshot.Display, "inline")
}

// A lineText is one range's part of a line while the line is put together.
type lineText struct {
	position int
	rows     []lineRow
	marker   bool
}

func (text lineText) first() lineRow { return text.rows[0] }
func (text lineText) last() lineRow  { return text.rows[len(text.rows)-1] }

// lineGap is what stands between two neighboring texts: images small enough to
// belong to a line, and whether there is a space that the page does not display.
type lineGap struct {
	images []int
	space  bool
}

// collectVisualLine gathers the parts of the line at an offset of a range, or
// without left, those from that offset on. Neighbors join by rules that do not
// depend on where the walk starts, so every position on a line gives that line.
func collectVisualLine(ctx context.Context, reader *visualLineReader, position, offset int, left bool) ([]visualLinePart, error) {
	flow := reader.layout.flow[position]
	if small, err := reader.smallImage(ctx, position); err != nil || small {
		if err != nil {
			return nil, err
		}
		return collectImageLine(ctx, reader, position, left)
	}
	if !flow.text {
		return nil, nil
	}
	rows, marker, err := reader.lineRows(ctx, position, offset)
	if err != nil {
		return nil, ignoreNoCaret(err)
	}
	item := reader.ranges[position]
	if left && flow.group != 0 && !visualLineText(rows[0].DocumentCaretText) && undisplayedSpace(rows) {
		if text, _, err := reader.neighbor(ctx, position, -1); err != nil || text != nil && reader.sameGroup(text.position, position) && !text.last().endsLine() {
			if err != nil {
				return nil, err
			}
			return collectVisualLine(ctx, reader, text.position, reader.ranges[text.position].end-1, true)
		}
	}
	for _, row := range rows {
		if !visualLineText(row.DocumentCaretText) {
			return nil, nil
		}
	}
	if left && rows[0].Start == item.start {
		// The rest of a word belongs to the line that the word starts on.
		if head, err := reader.splitWord(ctx, position, item.start); err != nil || head > 0 && !flow.short {
			if err != nil {
				return nil, err
			}
			return collectVisualLine(ctx, reader, position-1, reader.ranges[position-1].end-1, true)
		}
	}
	if !left {
		for len(rows) > 1 && rows[0].End <= offset {
			rows = rows[1:]
		}
		if offset > rows[0].Start && offset < rows[0].End {
			cut := rows[0].cut
			if rows[0], err = rows[0].slice(offset, rows[0].End); err != nil {
				return nil, ignoreNoCaret(err)
			}
			// Starting inside a native row alone does not make another line.
			rows[0].cut = cut
		}
	}
	anchor := lineText{position, rows, marker}
	line := reader.textParts(anchor)
	if left {
		for current := anchor; current.first().Start == reader.ranges[current.position].start; {
			text, gap, err := reader.neighbor(ctx, current.position, -1)
			if err != nil {
				return nil, err
			}
			joined, space := false, false
			if text != nil {
				if joined, space, err = reader.joins(ctx, *text, current, gap); err != nil {
					return nil, err
				}
			}
			if !joined && text != nil && reader.sameGroup(text.position, current.position) && !text.last().endsLine() {
				// Images between two rows of a block end the first row.
				break
			}
			if !joined {
				gap.images = slices.DeleteFunc(gap.images, func(image int) bool { return !reader.sameGroup(image, current.position) })
			}
			images := reader.imageParts(gap.images)
			line[0].space = space || len(images) > 0
			line = append(images, line...)
			if !joined {
				break
			}
			if len(images) > 0 {
				images[0].space = true
				line[0].space = true
			}
			line = append(reader.textParts(*text), line...)
			current = *text
			if err := checkLineSize(line); err != nil {
				return nil, err
			}
		}
	}
	return reader.extendLine(ctx, line, anchor)
}

// extendLine adds what follows a text on its line.
func (reader *visualLineReader) extendLine(ctx context.Context, line []visualLinePart, current lineText) ([]visualLinePart, error) {
	for current.last().End == reader.ranges[current.position].end {
		text, gap, err := reader.neighbor(ctx, current.position, 1)
		if err != nil {
			return nil, err
		}
		joined, space := false, false
		if text != nil {
			if joined, space, err = reader.joins(ctx, current, *text, gap); err != nil {
				return nil, err
			}
		}
		if !joined {
			gap.images = slices.DeleteFunc(gap.images, func(image int) bool { return !reader.sameGroup(image, current.position) })
			if current.last().endsLine() {
				gap.images = nil
			}
		}
		images := reader.imageParts(gap.images)
		line = append(line, images...)
		if !joined {
			break
		}
		parts := reader.textParts(*text)
		parts[0].space = space || len(images) > 0
		line = append(line, parts...)
		current = *text
		if err := checkLineSize(line); err != nil {
			return nil, err
		}
	}
	return line, nil
}

// collectImageLine finds the text an image belongs to: the text before it in its
// block, or else the text after it.
func collectImageLine(ctx context.Context, reader *visualLineReader, position int, left bool) ([]visualLinePart, error) {
	before, _, err := reader.neighbor(ctx, position, -1)
	if err != nil {
		return nil, err
	}
	if before != nil && (!reader.sameGroup(before.position, position) || before.last().endsLine()) {
		before = nil
	}
	if left && before != nil {
		return collectVisualLine(ctx, reader, before.position, reader.ranges[before.position].end-1, true)
	}
	after, gap, err := reader.neighbor(ctx, position, 1)
	if err != nil {
		return nil, err
	}
	if after != nil && !reader.sameGroup(position, after.position) {
		after = nil
	}
	if left {
		if after == nil || strings.HasPrefix(after.first().raw(), "\n") {
			return nil, nil
		}
		return collectVisualLine(ctx, reader, after.position, reader.ranges[after.position].start, true)
	}
	gap.images = slices.DeleteFunc(append([]int{position}, gap.images...), func(image int) bool { return !reader.sameGroup(image, position) })
	line := reader.imageParts(gap.images)
	if after == nil {
		return line, nil
	}
	if before != nil {
		if joined, _, err := reader.joins(ctx, *before, *after, gap); err != nil || !joined {
			return line, err
		}
	} else if strings.HasPrefix(after.first().raw(), "\n") {
		return line, nil
	}
	parts := reader.textParts(*after)
	parts[0].space = true
	return reader.extendLine(ctx, append(line, parts...), *after)
}

// neighbor returns the closest text before or after a range with what stands
// between them, or no text where a control or an unreadable object does.
func (reader *visualLineReader) neighbor(ctx context.Context, position, direction int) (*lineText, lineGap, error) {
	var gap lineGap
	for next := position + direction; next >= 0 && next < len(reader.ranges) && len(gap.images) < 64; next += direction {
		flow := reader.layout.flow[next]
		small, err := reader.smallImage(ctx, next)
		if err != nil {
			return nil, gap, err
		}
		if small {
			if direction < 0 {
				gap.images = append([]int{next}, gap.images...)
			} else {
				gap.images = append(gap.images, next)
			}
			continue
		}
		if !flow.text {
			break
		}
		offset := reader.ranges[next].start
		if direction < 0 {
			offset = reader.ranges[next].end - 1
		}
		rows, marker, err := reader.lineRows(ctx, next, offset)
		if errors.Is(err, atspi.ErrNoDocumentCaret) {
			break
		}
		if err != nil {
			return nil, gap, err
		}
		if flow.group != 0 && undisplayedSpace(rows) {
			gap.space = true
			continue
		}
		for _, row := range rows {
			if !visualLineText(row.DocumentCaretText) {
				return nil, gap, nil
			}
		}
		return &lineText{next, rows, marker}, gap, nil
	}
	return nil, gap, nil
}

// undisplayedSpace reports a space that disappears where the screen wraps a line.
func undisplayedSpace(rows []lineRow) bool {
	return len(rows) == 1 && !rows[0].Bounds.Valid() && !rows[0].endsLine() && rows[0].raw() != "" && strings.TrimSpace(rows[0].raw()) == ""
}

func (reader *visualLineReader) sameGroup(first, second int) bool {
	return reader.layout.flow[first].group != 0 && reader.layout.flow[first].group == reader.layout.flow[second].group
}

// joins reports whether two neighboring texts share a line, and whether a space
// belongs between them.
func (reader *visualLineReader) joins(ctx context.Context, before, after lineText, gap lineGap) (bool, bool, error) {
	if reader.layout.owners[reader.ranges[before.position].index] != reader.layout.owners[reader.ranges[after.position].index] ||
		before.last().End != reader.ranges[before.position].end || after.first().Start != reader.ranges[after.position].start {
		return false, false, nil
	}
	// A hard newline ends the line, even when a provider reports identical or
	// overlapping bounds for both rows.
	if before.last().endsLine() || strings.HasPrefix(after.first().RawText, "\n") || strings.HasPrefix(after.first().Text, "\n") {
		return false, false, nil
	}
	last, _ := utf8.DecodeLastRuneInString(before.last().raw())
	first, _ := utf8.DecodeRuneInString(after.first().raw())
	spaced := unicode.IsSpace(last) || unicode.IsSpace(first)
	sameRow := visualLineBounds(before.last().Bounds, after.first().Bounds)
	beforeFlow, afterFlow := reader.layout.flow[before.position], reader.layout.flow[after.position]
	if reader.sameGroup(before.position, after.position) && beforeFlow.short {
		if sameRow {
			return true, !spaced && (gap.space || visualLineSpace(before.last().DocumentCaretText, after.first().DocumentCaretText)), nil
		}
		// Inline blocks can wrap with nothing between them.
		space := !spaced && (gap.space || beforeFlow.box != afterFlow.box)
		return spaced || space || len(gap.images) > 0 || wrapsWithoutSpace(before.last(), after.first()), space, nil
	}
	head, err := reader.splitWord(ctx, after.position, reader.ranges[after.position].start)
	if err != nil || head > 0 {
		return err == nil, false, err
	}
	// Text that only finishes a split word ends its line.
	start := reader.ranges[before.position].start
	if head, err = reader.splitWord(ctx, before.position, start); err != nil || head > 0 && before.last().End <= start+head {
		return false, false, err
	}
	if !before.marker && len(before.rows) > 1 && !visualLineBounds(before.first().Bounds, before.last().Bounds) {
		return false, false, nil
	}
	if !sameRow && !(before.marker && besideRow(before.last().Bounds, after.first().Bounds)) &&
		!(after.marker && besideRow(after.first().Bounds, before.last().Bounds)) {
		return false, false, nil
	}
	return true, !spaced && (gap.space || visualLineSpace(before.last().DocumentCaretText, after.first().DocumentCaretText)), nil
}

func (reader *visualLineReader) textParts(text lineText) []visualLinePart {
	parts := make([]visualLinePart, 0, len(text.rows))
	for _, row := range text.rows {
		parts = append(parts, visualLinePart{index: reader.ranges[text.position].index, text: row.DocumentCaretText, cut: row.cut})
	}
	return parts
}

func (reader *visualLineReader) imageParts(positions []int) []visualLinePart {
	parts := make([]visualLinePart, 0, len(positions))
	for _, position := range positions {
		index := reader.ranges[position].index
		label := imageLabel(reader.doc.Nodes[index].Snapshot)
		parts = append(parts, visualLinePart{index: index, space: true, text: atspi.DocumentCaretText{End: 1, CharacterCount: 1, Text: label, RawText: label}})
	}
	return parts
}

func checkLineSize(line []visualLinePart) error {
	characters := 0
	for _, part := range line {
		characters += utf8.RuneCountInString(part.text.Text)
	}
	if len(line) > 256 || characters > 65536 {
		return errors.New("document visual line exceeds capture limit")
	}
	return nil
}

func visualLineText(text atspi.DocumentCaretText) bool {
	return text.Bounds.Valid() && text.Start >= 0 && text.End > text.Start && text.End <= text.CharacterCount &&
		!strings.ContainsRune(text.Text, '\ufffc') && (text.Text != "" || text.RawText != "")
}

func visualLineBounds(first, second atspi.Rectangle) bool {
	if !first.Valid() || !second.Valid() {
		return false
	}
	top := max(int64(first.Y), int64(second.Y))
	bottom := min(int64(first.Y)+int64(first.Height), int64(second.Y)+int64(second.Height))
	return bottom > top && math.Abs(float64(first.Y)+float64(first.Height)/2-float64(second.Y)-float64(second.Height)/2) <= 5
}

// besideRow reports whether a list marker or line break stands beside a row of
// text. Both keep their block's font size, so large text has a different center.
func besideRow(marker, text atspi.Rectangle) bool {
	if !marker.Valid() || !text.Valid() {
		return false
	}
	center := int64(marker.Y) + int64(marker.Height)/2
	return center >= int64(text.Y) && center < int64(text.Y)+int64(text.Height)
}

func visualLineSpace(first, second atspi.DocumentCaretText) bool {
	left, right := first.RawText, second.RawText
	if left == "" {
		left = first.Text
	}
	if right == "" {
		right = second.Text
	}
	last, _ := utf8.DecodeLastRuneInString(left)
	start, size := utf8.DecodeRuneInString(right)
	// Padding before closing punctuation is no space, but a name such as
	// .profile keeps the space before it.
	if after, _ := utf8.DecodeRuneInString(right[size:]); strings.ContainsRune(".,;:!?)]}\u201d\u2019\u00bb", start) && !unicode.IsLetter(after) && !unicode.IsDigit(after) {
		return false
	}
	gap := max(int64(second.Bounds.X)-int64(first.Bounds.X)-int64(first.Bounds.Width), int64(first.Bounds.X)-int64(second.Bounds.X)-int64(second.Bounds.Width))
	return gap > 1 && !unicode.IsSpace(last) && !unicode.IsSpace(start)
}

func assembleVisualLine(tree *atspi.AccessibleTree, doc atspi.DocumentSnapshot, parts []visualLinePart) (atspi.DocumentLine, string, bool) {
	misspelled := false
	line := atspi.DocumentLine{Document: doc.Context.TopLevel}
	var raw strings.Builder
	for i, part := range parts {
		value := part.text.RawText
		if value == "" {
			value = part.text.Text
		}
		// Preserve native spacing and punctuation across span boundaries.
		separator := ""
		if i > 0 && part.space {
			if last, _ := utf8.DecodeLastRuneInString(raw.String()); !unicode.IsSpace(last) {
				separator = " "
			}
		}
		raw.WriteString(separator)
		raw.WriteString(value)
		snapshot := doc.Nodes[part.index].Snapshot
		owner, _ := tree.DocumentContext(doc.Nodes[part.index].Reference)
		snapshot.BrailleContext = owner.Ancestors
		line.SourceContexts = append(line.SourceContexts, owner.Ancestors)
		snapshot.Misspelled = part.text.Misspelled
		snapshot.GrammarError = part.text.GrammarError
		misspelled = misspelled || part.text.Misspelled
		line.Contents = append(line.Contents, atspi.DocumentContent{Reference: doc.Nodes[part.index].Reference, Snapshot: snapshot,
			Start: part.text.Start, End: part.text.End, Text: part.text.Text, RawText: value, Separator: separator, Bounds: part.text.Bounds})
	}
	return line, raw.String(), misspelled
}
