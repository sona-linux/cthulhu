// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

const (
	// A block of text this short reads as one line however the page wraps it.
	shortBlockCharacters = 100
	// A longer run without spaces, such as encoded data, splits with the screen.
	longestWholeWord = 300
	// Larger images are content of their own rather than part of a sentence.
	smallImageHeight = 64
	// How long to wait for a browser to lay out text it has not placed yet.
	layoutDelay = 20 * time.Millisecond
	// How often to read a line in all while the page keeps scrolling.
	steadyAttempts = 5
)

// lineLayout holds what the captured page says about how its text flows. It is
// indexed by range position and never uses captured positions on screen, which
// change when the page scrolls.
type lineLayout struct {
	owners map[int]atspi.ObjectID
	flow   []flowRange
}

type flowRange struct {
	// group numbers the neighboring ranges that flow together in one block of
	// known display, or is 0 for text that keeps the rows of the screen.
	group int
	// box is the inline block around the text. Its edges also separate words.
	box   atspi.ObjectID
	short bool
	text  bool
	// image reports an image that cannot be clicked. Only its current size
	// tells whether it belongs to a line; see smallImage.
	image bool
}

func newLineLayout(nodes []atspi.DocumentNode, ranges []caretRange) *lineLayout {
	layout := &lineLayout{owners: visualLineOwners(nodes), flow: make([]flowRange, len(ranges))}
	type context struct {
		block, box atspi.ObjectID
		clickable  bool
	}
	contexts := make(map[atspi.ObjectID]context, len(nodes))
	for _, node := range nodes {
		snapshot, around := node.Snapshot, contexts[node.Parent]
		inline := inlineDisplay(snapshot) || snapshot.Display == "contents" || strings.HasPrefix(snapshot.Display, "ruby") ||
			snapshot.Display == "" && snapshot.Role == "static"
		if !inline {
			// Without a display there is no telling how the text flows.
			around.block, around.box = atspi.ObjectID{}, atspi.ObjectID{}
			if snapshot.Display != "" {
				around.block = node.Reference.ID()
			}
		} else if snapshot.Display != "inline" && inlineDisplay(snapshot) {
			around.box = node.Reference.ID()
		}
		around.clickable = around.clickable || snapshot.Role == "link" || snapshot.SupportsClick && !atspi.IsWebDocumentRole(snapshot.Role)
		contexts[node.Reference.ID()] = around
	}
	group, start, characters := 0, 0, 0
	var block, owner atspi.ObjectID
	finish := func(end int) {
		for position := start; position < end; position++ {
			layout.flow[position].short = characters <= shortBlockCharacters
		}
	}
	for position, item := range ranges {
		node := nodes[item.index]
		snapshot, around, entry := node.Snapshot, contexts[node.Reference.ID()], &layout.flow[position]
		itemOwner := layout.owners[item.index]
		entry.box = around.box
		entry.text = itemOwner.Valid() && !snapshot.Editable && !wholeCaretNode(snapshot) && snapshot.CharacterCount > 0
		entry.image = snapshot.Role == "image" && wholeCaretNode(snapshot) && !around.clickable && !snapshot.Focusable && !snapshot.Editable
		member := (entry.text || entry.image) && around.block.Valid()
		if !member || around.block != block || entry.text && owner.Valid() && itemOwner != owner {
			finish(position)
			start, characters, block, owner = position, 0, atspi.ObjectID{}, atspi.ObjectID{}
			if !member {
				start++
				continue
			}
			group++
			block = around.block
		}
		if entry.text {
			owner = itemOwner
			characters += item.end - item.start
		} else {
			characters += utf8.RuneCountInString(imageLabel(snapshot))
		}
		entry.group = group
	}
	finish(len(ranges))
	return layout
}

func imageLabel(snapshot atspi.Snapshot) string {
	if name := strings.TrimSpace(snapshot.Name); name != "" {
		return name
	}
	return strings.TrimSpace(snapshot.Description)
}

// A lineRow is the part of one native row that belongs to a line.
type lineRow struct {
	atspi.DocumentCaretText
	// cut reports that the line ends or starts inside the native row.
	cut bool
}

func (row lineRow) raw() string {
	if row.RawText == "" {
		return row.Text
	}
	return row.RawText
}

func (row lineRow) endsLine() bool {
	return strings.ContainsAny(row.RawText, "\r\n") || strings.ContainsAny(row.Text, "\r\n")
}

func (row lineRow) slice(start, end int) (lineRow, error) {
	start, end = max(start, row.Start), min(end, row.End)
	if start == row.Start && end == row.End {
		return row, nil
	}
	runes := []rune(row.raw())
	if start >= end || len(runes) != row.End-row.Start {
		return lineRow{}, atspi.ErrNoDocumentCaret
	}
	row.RawText = string(runes[start-row.Start : end-row.Start])
	row.Text = strings.Join(strings.Fields(row.RawText), " ")
	row.Start, row.End, row.cut = start, end, true
	return row, nil
}

// smallImage reports whether a range is an image that reads with its text.
func (reader *visualLineReader) smallImage(ctx context.Context, position int) (bool, error) {
	flow := reader.layout.flow[position]
	source, ok := reader.DocumentCaretReader.(DocumentBoundsReader)
	if !flow.image || flow.group == 0 || !ok {
		return false, nil
	}
	object := reader.doc.Nodes[reader.ranges[position].index].Reference
	key := visualLineKey{object, 0, atspi.DocumentCaretObject}
	cached, found := reader.cache[key]
	if !found {
		var err error
		if cached.Bounds, err = source.ReadDocumentBounds(ctx, object); err != nil {
			return false, ignoreNoCaret(err)
		}
		reader.cache[key] = cached
	}
	return cached.Bounds.Valid() && cached.Bounds.Height <= smallImageHeight, nil
}

// native reads the row the browser displays at an offset of a range.
func (reader *visualLineReader) native(ctx context.Context, position, offset int) (lineRow, error) {
	text, err := readCaretRange(ctx, reader, reader.doc, reader.ranges[position], offset, atspi.DocumentCaretLine)
	if err != nil || text.Bounds.Valid() || strings.TrimSpace(text.Text) == "" || reader.layout.flow[position].group == 0 || reader.waited {
		return lineRow{DocumentCaretText: text}, err
	}
	// Firefox fetches the layout of text when it is first asked for, and until
	// then reports all of it as one row without a place. Part of a line would be
	// skipped then, so ask again, once per move as some text never gets a place.
	reader.waited = true
	select {
	case <-ctx.Done():
		return lineRow{}, ctx.Err()
	case <-time.After(layoutDelay):
	}
	reader.forget()
	text, err = readCaretRange(ctx, reader, reader.doc, reader.ranges[position], offset, atspi.DocumentCaretLine)
	return lineRow{DocumentCaretText: text}, err
}

// rows returns the native rows, whole or in part, that make up the line at an
// offset of one range. Neighboring ranges can add to the line; see collectVisualLine.
func (reader *visualLineReader) rows(ctx context.Context, position, offset int) ([]lineRow, error) {
	item, flow := reader.ranges[position], reader.layout.flow[position]
	offset = max(item.start, min(offset, item.end-1))
	row, err := reader.native(ctx, position, offset)
	if err != nil || !flow.text || flow.group == 0 || row.Start > offset || row.End <= offset || !row.Bounds.Valid() {
		return []lineRow{row}, err
	}
	if flow.short {
		return reader.shortRows(ctx, position, row)
	}
	head, err := reader.splitWord(ctx, position, row.Start)
	if err != nil {
		return nil, err
	}
	start, end := row.Start+head, row.End
	if offset < start {
		if row.Start > item.start {
			return reader.rows(ctx, position, row.Start-1)
		}
		start, end = item.start, start
	} else if end < item.end {
		tail, err := reader.splitWord(ctx, position, end)
		if err != nil {
			return nil, err
		}
		end += tail
	}
	var rows []lineRow
	for {
		part, err := row.slice(start, end)
		if err != nil {
			return nil, err
		}
		rows = append(rows, part)
		if row.End >= end {
			return rows, nil
		}
		next, err := reader.native(ctx, position, row.End)
		if err != nil {
			return nil, err
		}
		if next.Start != row.End || next.End <= next.Start {
			return rows, nil
		}
		row = next
	}
}

// shortRows extends a row over its whole range, up to the page's own line breaks.
func (reader *visualLineReader) shortRows(ctx context.Context, position int, row lineRow) ([]lineRow, error) {
	item, rows := reader.ranges[position], []lineRow{row}
	for rows[0].Start > item.start {
		previous, err := reader.native(ctx, position, rows[0].Start-1)
		if err != nil && !errors.Is(err, atspi.ErrNoDocumentCaret) {
			return nil, err
		}
		if err != nil || previous.End != rows[0].Start || previous.Start >= previous.End || previous.endsLine() || !previous.Bounds.Valid() {
			break
		}
		rows = append([]lineRow{previous}, rows...)
	}
	for last := row; last.End < item.end && !last.endsLine(); {
		next, err := reader.native(ctx, position, last.End)
		if err != nil && !errors.Is(err, atspi.ErrNoDocumentCaret) {
			return nil, err
		}
		if err != nil || next.Start != last.End || next.Start >= next.End || !next.Bounds.Valid() {
			break
		}
		rows, last = append(rows, next), next
	}
	return rows, nil
}

// read returns one range's part of a line as a single text for cursor movement.
func (reader *visualLineReader) read(ctx context.Context, position, offset int, unit atspi.DocumentCaretUnit) (atspi.DocumentCaretText, error) {
	rows, err := reader.rows(ctx, position, offset)
	if err != nil {
		return atspi.DocumentCaretText{}, err
	}
	if len(rows) == 1 && !rows[0].cut {
		if unit == atspi.DocumentCaretLine {
			return rows[0].DocumentCaretText, nil
		}
		return readCaretRange(ctx, reader, reader.doc, reader.ranges[position], offset, unit)
	}
	text := rows[0].DocumentCaretText
	text.RawText = rows[0].raw()
	for _, row := range rows[1:] {
		text.RawText += row.raw()
		text.End = row.End
		text.Misspelled, text.GrammarError = text.Misspelled || row.Misspelled, text.GrammarError || row.GrammarError
	}
	spoken := []rune(text.RawText)
	if unit == atspi.DocumentCaretLineRemainder && offset > text.Start && offset < text.End && len(spoken) == text.End-text.Start {
		// The raw text keeps the whole line, as the native remainder does.
		spoken = spoken[offset-text.Start:]
		text.Start = offset
	}
	text.Text = strings.Join(strings.Fields(string(spoken)), " ")
	return text, nil
}

// splitWord returns how many characters after a row's start finish a word that
// began on the row above. They are read with that row, so a line never ends in
// the middle of a word. Writing without spaces wraps anywhere and has no such words.
func (reader *visualLineReader) splitWord(ctx context.Context, position, start int) (int, error) {
	item := reader.ranges[position]
	if reader.layout.flow[position].group == 0 {
		return 0, nil
	}
	before, edge := position, start-1
	if start == item.start {
		if !reader.sameWordFlow(position-1, position) {
			return 0, nil
		}
		before, edge = position-1, reader.ranges[position-1].end-1
	}
	for _, side := range [][2]int{{before, edge}, {position, start}} {
		character, err := reader.character(ctx, side[0], side[1])
		if err != nil || wordBreak(character) || unicode.In(character, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar) {
			return 0, err
		}
	}
	if start == item.start {
		// Objects usually follow each other on one row. Then this text finishes
		// a split word only if all the text before it on the row does.
		above, err := reader.native(ctx, before, edge)
		if err != nil {
			return 0, ignoreNoCaret(err)
		}
		row, err := reader.native(ctx, position, start)
		if err != nil {
			return 0, ignoreNoCaret(err)
		}
		if !above.Bounds.Valid() || !row.Bounds.Valid() {
			return 0, nil
		}
		if visualLineBounds(above.Bounds, row.Bounds) {
			head, err := reader.splitWord(ctx, before, above.Start)
			if err != nil || head == 0 || above.Start+head < above.End {
				return 0, err
			}
		} else if !wrapsWithoutSpace(above, row) {
			return 0, nil
		}
	}
	length, inside := 0, 0
	for _, direction := range []int{-1, 1} {
		current, offset := position, start
		if direction < 0 {
			current, offset = before, edge
		}
		for {
			character, err := reader.character(ctx, current, offset)
			if err != nil {
				return 0, err
			}
			if wordBreak(character) {
				break
			}
			length++
			if direction > 0 && current == position {
				inside++
			}
			if length > longestWholeWord {
				return 0, nil
			}
			offset += direction
			if offset < reader.ranges[current].start {
				if !reader.sameWordFlow(current-1, current) {
					break
				}
				current--
				offset = reader.ranges[current].end - 1
			} else if offset >= reader.ranges[current].end {
				if !reader.sameWordFlow(current, current+1) {
					break
				}
				current++
				offset = reader.ranges[current].start
			}
		}
	}
	// Spaces after the word go with it, up to the end of a line, so that they do
	// not stay behind as an empty line.
	for start+inside < item.end {
		character, err := reader.character(ctx, position, start+inside)
		if err != nil {
			return 0, err
		}
		if !unicode.IsSpace(character) {
			break
		}
		inside++
		if character == '\n' {
			break
		}
	}
	return inside, nil
}

// wrapsWithoutSpace reports whether text without a space before it went on to
// the next row because the screen wrapped it. Otherwise the page broke the line
// there, which shows no other trace if the break is hidden from accessibility.
func wrapsWithoutSpace(above, below lineRow) bool {
	last, _ := utf8.DecodeLastRuneInString(above.raw())
	first, _ := utf8.DecodeRuneInString(below.raw())
	// Neither side of a deliberate break looks like this: a hyphen or an opening
	// bracket before it, or closing punctuation or a citation after it.
	if strings.ContainsRune("-\u2010\u2013\u2014\u00ad/\\?&=_.,;:|([{\u201c\u2018\u00ab", last) || strings.ContainsRune(".,;:!?)]}[\u201d\u2019\u00bb", first) {
		return true
	}
	// A provider can report one line for text that only starts on the row above.
	return below.Bounds.Y < above.Bounds.Y+above.Bounds.Height/2 && below.Bounds.Height > above.Bounds.Height
}

func ignoreNoCaret(err error) error {
	if errors.Is(err, atspi.ErrNoDocumentCaret) {
		return nil
	}
	return err
}

// sameWordFlow reports whether a word can continue from one range to the next.
func (reader *visualLineReader) sameWordFlow(first, second int) bool {
	if first < 0 || second >= len(reader.ranges) {
		return false
	}
	before, after := reader.layout.flow[first], reader.layout.flow[second]
	return before.group != 0 && before.group == after.group && before.box == after.box && before.text && after.text
}

func wordBreak(character rune) bool {
	return unicode.IsSpace(character) || character == '\u200b' || character == '\ufffc' || character == utf8.RuneError
}

// character returns one raw character of a range, or RuneError if it is not known.
func (reader *visualLineReader) character(ctx context.Context, position, offset int) (rune, error) {
	object := reader.doc.Nodes[reader.ranges[position].index].Reference
	var block atspi.DocumentCaretText
	if source, ok := reader.DocumentCaretReader.(DocumentCharacterReader); ok {
		// Blocks start at multiples of 128; a wrong guess only reads one again.
		key := visualLineKey{object, offset / 128, atspi.DocumentCaretCharacters}
		cached, found := reader.cache[key]
		if !found {
			var err error
			if cached, err = source.ReadDocumentCharacters(ctx, object, offset); err != nil {
				return utf8.RuneError, ignoreNoCaret(err)
			}
			reader.cache[key] = cached
		}
		block = cached
	} else {
		row, err := reader.native(ctx, position, offset)
		if err != nil {
			return utf8.RuneError, ignoreNoCaret(err)
		}
		block = row.DocumentCaretText
		block.RawText = row.raw()
	}
	runes := []rune(block.RawText)
	if offset < block.Start || offset >= block.End || len(runes) != block.End-block.Start {
		return utf8.RuneError, nil
	}
	return runes[offset-block.Start], nil
}
