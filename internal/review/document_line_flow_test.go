// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// A flowPiece is one object of a test page. Its text lists the rows the screen
// shows it on; a row after the first starts on the next screen row.
type flowPiece struct {
	block, display, role string
	rows                 []string
	height               int32
	clickable            bool
}

type flowReader struct {
	rows   map[atspi.ObjectID][]string
	tops   map[atspi.ObjectID]int32
	lefts  map[atspi.ObjectID]int32
	hidden map[atspi.ObjectID]bool
	images map[atspi.ObjectID]int32
}

func (reader flowReader) ReadDocumentBounds(_ context.Context, reference atspi.ObjectReference) (atspi.Rectangle, error) {
	height := reader.images[reference.ID()]
	return atspi.Rectangle{Width: height, Height: height}, nil
}

func (reader flowReader) ReadDocumentCaret(_ context.Context, reference atspi.ObjectReference, offset int, unit atspi.DocumentCaretUnit) (atspi.DocumentCaretText, error) {
	id := reference.ID()
	count := utf8.RuneCountInString(strings.Join(reader.rows[id], ""))
	start := 0
	for index, row := range reader.rows[id] {
		end := start + utf8.RuneCountInString(row)
		if offset >= end {
			start = end
			continue
		}
		if unit == atspi.DocumentCaretCharacter {
			value := string([]rune(row)[offset-start])
			return atspi.DocumentCaretText{Start: offset, End: offset + 1, Text: value, RawText: value, CharacterCount: count}, nil
		}
		text := atspi.DocumentCaretText{Start: start, End: end, Text: strings.Join(strings.Fields(row), " "), RawText: row, CharacterCount: count}
		if unit == atspi.DocumentCaretLineRemainder {
			text.Start = offset
			text.Text = strings.Join(strings.Fields(string([]rune(row)[offset-start:])), " ")
		}
		if !reader.hidden[id] {
			left := int32(0)
			if index == 0 {
				left = reader.lefts[id]
			}
			text.Bounds = atspi.Rectangle{X: left, Y: reader.tops[id] + int32(index)*20, Width: int32(end-start) * 8, Height: 18}
		}
		return text, nil
	}
	return atspi.DocumentCaretText{CharacterCount: count}, nil
}

func flowCursor(t *testing.T, pieces []flowPiece) (*DocumentCursor, flowReader) {
	t.Helper()
	reader := flowReader{map[atspi.ObjectID][]string{}, map[atspi.ObjectID]int32{}, map[atspi.ObjectID]int32{}, map[atspi.ObjectID]bool{}, map[atspi.ObjectID]int32{}}
	page := atspi.TreeNode{Snapshot: atspi.NewSnapshot("/doc", "", "document web", "", "")}
	page.Snapshot.BusName = webID("/doc").BusName
	var blocks, leaves []atspi.TreeNode
	top, left := int32(0), int32(0)
	for index, piece := range pieces {
		if index == 0 || pieces[index-1].block != piece.block {
			top, left = top+40, 0
			block := atspi.NewSnapshot("/"+piece.block, "", "paragraph", "", "")
			block.BusName, block.Display = webID("/").BusName, "block"
			blocks = append(blocks, atspi.TreeNode{Snapshot: block})
			page.Children = append(page.Children, webID("/"+piece.block))
		}
		path := fmt.Sprintf("/%s/%d", piece.block, index)
		id := webID(path)
		role := piece.role
		if role == "" {
			role = "static"
		}
		leaf := atspi.NewSnapshot(path, "", role, "", "")
		leaf.BusName, leaf.Display, leaf.SupportsClick = id.BusName, piece.display, piece.clickable
		if role == "image" {
			leaf.Name = piece.rows[0]
			reader.images[id] = piece.height
			left += piece.height
		} else {
			if strings.HasPrefix(piece.rows[0], "|") {
				// The object starts on a new screen row.
				piece.rows[0] = piece.rows[0][1:]
				top, left = top+20, 0
			}
			leaf.CharacterCount = utf8.RuneCountInString(strings.Join(piece.rows, ""))
			reader.rows[id], reader.tops[id], reader.lefts[id] = piece.rows, top, left
			reader.hidden[id] = piece.role == "" && strings.Join(piece.rows, "") == " "
			if len(piece.rows) > 1 {
				top, left = top+int32(len(piece.rows)-1)*20, 0
			}
			left += int32(utf8.RuneCountInString(piece.rows[len(piece.rows)-1])) * 8
		}
		blocks[len(blocks)-1].Children = append(blocks[len(blocks)-1].Children, id)
		leaves = append(leaves, atspi.TreeNode{Snapshot: leaf})
	}
	tree, err := atspi.NewAccessibleTree(webID("/doc"), slices.Concat([]atspi.TreeNode{page}, blocks, leaves))
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cursor.SyncFocus(t.Context(), leaves[0].Snapshot.ID()); err != nil {
		t.Fatal(err)
	}
	return cursor, reader
}

func TestDocumentLinesFollowTheText(t *testing.T) {
	long := strings.Repeat("long text ", 11)
	for name, test := range map[string]struct {
		pieces []flowPiece
		want   []string
	}{
		"short block that wraps": {[]flowPiece{{block: "a", rows: []string{"Automatic profile ", "selection"}}, {block: "b", rows: []string{"Next"}}},
			[]string{"Automatic profile selection", "Next"}},
		"short block of several objects": {[]flowPiece{{block: "a", rows: []string{"Look up "}}, {block: "a", display: "inline", rows: []string{"screen ", "reader"}}, {block: "a", rows: []string{" here"}}},
			[]string{"Look up screen reader here"}},
		"space lost at the wrap": {[]flowPiece{{block: "a", rows: []string{"One"}}, {block: "a", rows: []string{" "}}, {block: "a", rows: []string{"|two"}}},
			[]string{"One two"}},
		"inline blocks that wrap": {[]flowPiece{{block: "a", display: "inline-block", rows: []string{"Assistive technology"}}, {block: "a", display: "inline-block", rows: []string{"|Screen readers"}}},
			[]string{"Assistive technology Screen readers"}},
		"line break in a short block": {[]flowPiece{{block: "a", rows: []string{"First ", "half\n", "Second"}}},
			[]string{"First half", "Second"}},
		"long block keeps its rows": {[]flowPiece{{block: "a", rows: []string{long, "second row ", "third row"}}},
			[]string{strings.TrimSpace(long), "second row", "third row"}},
		"word split in one object": {[]flowPiece{{block: "a", rows: []string{long + "list-", "style-", "type property ", "last"}}},
			[]string{long + "list-style-type", "property", "last"}},
		"word split between objects": {[]flowPiece{{block: "a", rows: []string{long + "GStreamer-"}}, {block: "a", rows: []string{"|based"}}, {block: "a", rows: []string{", see [1]. More ", "text"}}},
			[]string{long + "GStreamer-based,", "see [1]. More", "text"}},
		"word that ends its row": {[]flowPiece{{block: "a", rows: []string{long + "half-", "way ", "more"}}, {block: "b", rows: []string{long + "half-", "way\n", "more"}}},
			[]string{long + "half-way", "more", long + "half-way", "more"}},
		"word split at the end": {[]flowPiece{{block: "a", rows: []string{long + "half-", "way"}}, {block: "a", rows: []string{" there"}}, {block: "b", rows: []string{"Next"}}},
			[]string{long + "half-way", "there", "Next"}},
		"inline block is not half a word": {[]flowPiece{{block: "a", rows: []string{long + "tag"}}, {block: "a", display: "inline-block", rows: []string{"|badge here"}}},
			[]string{long + "tag", "badge here"}},
		"word too long to keep whole": {[]flowPiece{{block: "a", rows: []string{strings.Repeat("x", 180), strings.Repeat("y", 180)}}},
			[]string{strings.Repeat("x", 180), strings.Repeat("y", 180)}},
		"line break hidden from accessibility": {[]flowPiece{{block: "a", rows: []string{"Published"}}, {block: "a", rows: []string{"|by Publisher"}}, {block: "a", rows: []string{"|Article"}}},
			[]string{"Published", "by Publisher", "Article"}},
		"citation on the next row": {[]flowPiece{{block: "a", rows: []string{long + "socket"}}, {block: "a", display: "inline", rows: []string{"|[13]"}}, {block: "a", rows: []string{". More"}}},
			[]string{long + "socket[13].", "More"}},
		"hidden line break in a long block": {[]flowPiece{{block: "a", rows: []string{long + "Published"}}, {block: "a", rows: []string{"|by Publisher"}}},
			[]string{long + "Published", "by Publisher"}},
		"writing without spaces": {[]flowPiece{{block: "a", rows: []string{long + "\u6f22\u5b57", "\u6f22\u5b57"}}},
			[]string{long + "\u6f22\u5b57", "\u6f22\u5b57"}},
		"small image with its text": {[]flowPiece{{block: "a", rows: []string{"frame"}}, {block: "a", role: "image", display: "inline", rows: []string{"Deprecated"}, height: 16}, {block: "b", role: "image", display: "inline", rows: []string{"Warning"}, height: 16}, {block: "b", rows: []string{"Hot"}}},
			[]string{"frame Deprecated", "Warning Hot"}},
		"small image between rows": {[]flowPiece{{block: "a", rows: []string{long}}, {block: "a", role: "image", display: "inline", rows: []string{"Icon"}, height: 16}, {block: "a", rows: []string{"|second row"}}},
			[]string{long + "Icon", "second row"}},
		"images with stops of their own": {[]flowPiece{{block: "a", rows: []string{"Text"}}, {block: "a", role: "image", display: "inline", rows: []string{"Photo"}, height: 300}, {block: "b", rows: []string{"Text"}}, {block: "b", role: "image", display: "inline", rows: []string{"Button"}, height: 16, clickable: true}, {block: "c", role: "image", display: "inline", rows: []string{"Alone"}, height: 16}},
			[]string{"Text", "Photo", "Text", "Button", "Alone"}},
	} {
		t.Run(name, func(t *testing.T) {
			cursor, reader := flowCursor(t, test.pieces)
			read := func(start, step DocumentCaretCommand) []string {
				var lines []string
				for command := start; len(lines) < 20; command = step {
					move, err := cursor.MoveCaret(t.Context(), reader, command)
					if err != nil {
						t.Fatal(err)
					}
					if !move.Moved {
						break
					}
					text := move.Text
					if text == "" {
						text = move.Position.Snapshot.Name
					}
					lines = append(lines, text)
				}
				return lines
			}
			if got := read(CaretDocumentStart, CaretNextLine); !slices.Equal(got, test.want) {
				t.Errorf("down:\n got %q\nwant %q", got, test.want)
			}
			slices.Reverse(test.want)
			if got := read(CaretDocumentEnd, CaretPreviousLine); !slices.Equal(got, test.want) {
				t.Errorf("up:\n got %q\nwant %q", got, test.want)
			}
			slices.Reverse(test.want)
			if slices.ContainsFunc(test.pieces, func(piece flowPiece) bool { return piece.role == "image" }) {
				return
			}
			// Home from any character of a line leads to where Down put the cursor.
			for line := range test.want {
				for character := 1; character < utf8.RuneCountInString(test.want[line])-2; character++ {
					move, err := cursor.MoveCaret(t.Context(), reader, CaretDocumentStart)
					for step := 0; step < line && err == nil; step++ {
						move, err = cursor.MoveCaret(t.Context(), reader, CaretNextLine)
					}
					start := move.Position
					for step := 0; step < character && err == nil; step++ {
						_, err = cursor.MoveCaret(t.Context(), reader, CaretNextCharacter)
					}
					if err == nil {
						move, err = cursor.MoveCaret(t.Context(), reader, CaretLineStart)
					}
					if err != nil || move.Position.Object != start.Object || move.Position.Offset != start.Offset {
						t.Fatalf("line %d: Home after %d characters went to %s %d, not %s %d (%v)", line, character, move.Position.Object.ID().Path, move.Position.Offset, start.Object.ID().Path, start.Offset, err)
					}
				}
			}
		})
	}
}

// lateReader has no layout for its text until it has been asked once.
type lateReader struct {
	flowReader
	asked map[atspi.ObjectID]bool
}

func (reader lateReader) ReadDocumentCaret(ctx context.Context, reference atspi.ObjectReference, offset int, unit atspi.DocumentCaretUnit) (atspi.DocumentCaretText, error) {
	text, err := reader.flowReader.ReadDocumentCaret(ctx, reference, offset, unit)
	if unit != atspi.DocumentCaretCharacter && !reader.asked[reference.ID()] {
		reader.asked[reference.ID()] = true
		whole := strings.Join(reader.rows[reference.ID()], "")
		text.Start, text.End, text.Text, text.RawText, text.Bounds = 0, utf8.RuneCountInString(whole), whole, whole, atspi.Rectangle{}
	}
	return text, err
}

func TestDocumentLineWaitsForLayout(t *testing.T) {
	first := strings.Repeat("long text ", 11)
	cursor, reader := flowCursor(t, []flowPiece{{block: "a", rows: []string{first, "with words and "}}, {block: "a", display: "inline", rows: []string{"a link"}}, {block: "b", rows: []string{"Next"}}})
	if _, err := cursor.MoveCaret(t.Context(), reader, CaretDocumentEnd); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"with words and a link", strings.TrimSpace(first)} {
		move, err := cursor.MoveCaret(t.Context(), lateReader{reader, map[atspi.ObjectID]bool{webID("/b/2"): true, webID("/a/1"): true}}, CaretPreviousLine)
		if err != nil || move.Text != want {
			t.Fatalf("reading up: %q, %v; want %q", move.Text, err, want)
		}
	}
}

// scrollingReader scrolls the page after some reads, as a browser does a moment
// after the cursor moved.
type scrollingReader struct {
	flowReader
	reads, after *int
	every        bool
}

func (reader scrollingReader) ReadDocumentCaret(ctx context.Context, reference atspi.ObjectReference, offset int, unit atspi.DocumentCaretUnit) (atspi.DocumentCaretText, error) {
	text, err := reader.flowReader.ReadDocumentCaret(ctx, reference, offset, unit)
	*reader.reads++
	if text.Bounds.Valid() && *reader.reads > *reader.after {
		text.Bounds.Y += 57
		if reader.every {
			text.Bounds.Y += int32(*reader.reads) * 20
		}
	}
	return text, err
}

func TestDocumentLineWhilePageScrolls(t *testing.T) {
	start := strings.Repeat("long text ", 11)
	pieces := func() []flowPiece {
		return []flowPiece{{block: "a", rows: []string{start, "with words and "}}, {block: "a", display: "inline", rows: []string{"a link"}},
			{block: "a", display: "inline", rows: []string{"-based thing ", "and the rest of it"}}, {block: "b", rows: []string{"Next"}}}
	}
	want := []string{"and the rest of it", "with words and a link-based thing", strings.TrimSpace(start)}
	for after := range 30 {
		cursor, reader := flowCursor(t, pieces())
		if _, err := cursor.MoveCaret(t.Context(), reader, CaretDocumentEnd); err != nil {
			t.Fatal(err)
		}
		for _, line := range want {
			reads := 0
			move, err := cursor.MoveCaret(t.Context(), scrollingReader{reader, &reads, &after, false}, CaretPreviousLine)
			if err != nil || move.Text != line {
				t.Fatalf("scrolled after %d reads: %q, %v; want %q", after, move.Text, err, line)
			}
		}
	}
	// A page that never stops must not hold up reading.
	cursor, reader := flowCursor(t, pieces())
	if _, err := cursor.MoveCaret(t.Context(), reader, CaretDocumentEnd); err != nil {
		t.Fatal(err)
	}
	reads, after := 0, 0
	if move, err := cursor.MoveCaret(t.Context(), scrollingReader{reader, &reads, &after, true}, CaretPreviousLine); err != nil || !move.Moved {
		t.Fatalf("endless scrolling: %+v, %v", move, err)
	}
}
