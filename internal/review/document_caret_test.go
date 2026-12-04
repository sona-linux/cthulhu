// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

type caretTextReader map[atspi.ObjectID]string

func (reader caretTextReader) ReadDocumentCaret(_ context.Context, reference atspi.ObjectReference, offset int, unit atspi.DocumentCaretUnit) (atspi.DocumentCaretText, error) {
	value := reader[reference.ID()]
	runes := []rune(value)
	if offset < 0 || offset >= len(runes) {
		return atspi.DocumentCaretText{CharacterCount: len(runes)}, nil
	}
	if unit == atspi.DocumentCaretCharacter {
		return atspi.DocumentCaretText{Start: offset, End: offset + 1, Text: string(runes[offset]), CharacterCount: len(runes)}, nil
	}
	if unit == atspi.DocumentCaretWord {
		start := offset
		for start > 0 && !unicode.IsSpace(runes[start-1]) {
			start--
		}
		end := offset
		for end < len(runes) && !unicode.IsSpace(runes[end]) {
			end++
		}
		for end < len(runes) && unicode.IsSpace(runes[end]) {
			end++
		}
		return atspi.DocumentCaretText{Start: start, End: end, Text: string(runes[start:end]), CharacterCount: len(runes)}, nil
	}
	start, end := offset, offset
	for start > 0 && runes[start-1] != '\n' {
		start--
	}
	if unit == atspi.DocumentCaretLineRemainder {
		start = offset
	}
	for end < len(runes) && runes[end] != '\n' {
		end++
	}
	if end < len(runes) {
		end++
	}
	return atspi.DocumentCaretText{Start: start, End: end, Text: string(runes[start:end]), CharacterCount: len(runes)}, nil
}

func newCaretTextCursor(t *testing.T, reader caretTextReader) *DocumentCursor {
	t.Helper()
	nodes := []atspi.TreeNode{}
	for _, path := range []string{"/doc", "/text", "/next"} {
		snapshot := atspi.NewSnapshot(path, "", "static", "", "")
		snapshot.BusName = webID(path).BusName
		snapshot.CharacterCount = utf8.RuneCountInString(reader[webID(path)])
		node := atspi.TreeNode{Snapshot: snapshot}
		if path == "/doc" {
			node.Snapshot.Role = "document web"
			node.Children = []atspi.ObjectID{webID("/text"), webID("/next")}
		}
		nodes = append(nodes, node)
	}
	tree, err := atspi.NewAccessibleTree(webID("/doc"), nodes)
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cursor.SyncFocus(context.Background(), webID("/text")); err != nil {
		t.Fatal(err)
	}
	return cursor
}

func TestDocumentCaretFromTrailingNonTextObject(t *testing.T) {
	reader := caretTextReader{webID("/text"): "Last line"}
	for _, test := range []struct {
		command DocumentCaretCommand
		path    string
		moved   bool
	}{
		{CaretNextLine, "/next", false},
		{CaretPreviousLine, "/text", true},
		{CaretDocumentStart, "/text", true},
		{CaretDocumentEnd, "/text", true},
	} {
		t.Run(fmt.Sprint(test.command), func(t *testing.T) {
			cursor := newCaretTextCursor(t, reader)
			if _, err := cursor.SyncFocus(context.Background(), webID("/next")); err != nil {
				t.Fatal(err)
			}
			move, err := cursor.MoveCaret(context.Background(), reader, test.command)
			if err != nil || move.Moved != test.moved || move.Position.Object.ID() != webID(test.path) {
				t.Fatalf("move = %+v, %v", move, err)
			}
		})
	}
}

func TestDocumentCaretSkipsUnresolvedEmbeddedCharacters(t *testing.T) {
	reader := caretTextReader{webID("/text"): "A\ufffc\ufeffB", webID("/next"): "C"}
	cursor := newCaretTextCursor(t, reader)
	for _, step := range []struct {
		command DocumentCaretCommand
		text    string
		offset  int
	}{
		{CaretNextCharacter, "B", 3},
		{CaretPreviousCharacter, "A", 0},
	} {
		move, err := cursor.MoveCaret(context.Background(), reader, step.command)
		if err != nil || !move.Moved || move.Text != step.text || move.Position.Offset != step.offset {
			t.Fatalf("command %v: got %+v, %v", step.command, move, err)
		}
	}
}

func TestDocumentCaretMovesFromConversationIntoControls(t *testing.T) {
	reader := caretTextReader{
		webID("/message"): "Last reply",
		webID("/label"):   "Voice",
	}
	node := func(path, name, role string, count int, children ...string) atspi.TreeNode {
		snapshot := atspi.NewSnapshot(path, name, role, "", "")
		snapshot.BusName = webID(path).BusName
		snapshot.CharacterCount = count
		result := atspi.TreeNode{Snapshot: snapshot}
		for _, child := range children {
			result.Children = append(result.Children, webID(child))
		}
		return result
	}
	entry := node("/composer", "Message", "entry", 0)
	entry.Snapshot.Editable = true
	tree, err := atspi.NewAccessibleTree(webID("/doc"), []atspi.TreeNode{
		node("/doc", "", "document web", 0, "/message", "/voice", "/composer"),
		node("/message", "", "static", 10),
		node("/voice", "Voice", "button", 0, "/label"),
		node("/label", "", "static", 5),
		entry,
	})
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := cursor.SyncFocus(ctx, webID("/message")); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		command DocumentCaretCommand
		path    string
		moved   bool
	}{
		{CaretDocumentEnd, "/composer", true},
		{CaretPreviousLine, "/voice", true},
		{CaretPreviousLine, "/message", true},
		{CaretNextLine, "/voice", true},
		{CaretNextLine, "/composer", true},
		{CaretNextLine, "/composer", false},
		{CaretPreviousCharacter, "/voice", true},
		{CaretNextCharacter, "/composer", true},
	} {
		move, err := cursor.MoveCaret(ctx, reader, step.command)
		if err != nil || move.Moved != step.moved || move.Position.Object.ID() != webID(step.path) {
			t.Fatalf("command %v: got %+v, %v; want %s moved %t", step.command, move, err, step.path, step.moved)
		}
	}
}

func TestDocumentCaretReachesNamedImageInsideLink(t *testing.T) {
	ctx := context.Background()
	reader := caretTextReader{webID("/quote_text"): "Quote"}
	node := func(path, name, role string, count int, children ...string) atspi.TreeNode {
		snapshot := atspi.NewSnapshot(path, name, role, "", "")
		snapshot.BusName = webID(path).BusName
		snapshot.CharacterCount = count
		result := atspi.TreeNode{Snapshot: snapshot}
		for _, child := range children {
			result.Children = append(result.Children, webID(child))
		}
		return result
	}
	tree, err := atspi.NewAccessibleTree(webID("/doc"), []atspi.TreeNode{
		node("/doc", "", "document web", 0, "/quote", "/decorative", "/thumb", "/next"),
		node("/quote", "Quote", "link", 5, "/quote_text"),
		node("/quote_text", "", "static", 5),
		node("/decorative", "", "image", 0),
		node("/thumb", "Thumbs up", "link", 1, "/thumb_image"),
		node("/thumb_image", "Thumbs up", "image", 0),
		node("/next", "Next post", "heading", 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cursor.SyncFocus(ctx, webID("/quote_text")); err != nil {
		t.Fatal(err)
	}
	move, err := cursor.MoveCaret(ctx, reader, CaretNextLine)
	if err != nil || !move.Moved || move.Position.Object.ID() != webID("/thumb_image") {
		t.Fatalf("after Quote: %+v, %v", move, err)
	}
}

func TestDocumentCaretExplicitLinkPreservesNameInsteadOfBadge(t *testing.T) {
	ctx := context.Background()
	reader := caretTextReader{webID("/heading"): "Recent Games", webID("/badge"): "2", webID("/ordinary_text"): "Ordinary link"}
	node := func(path, name, role string, children ...string) atspi.TreeNode {
		snapshot := atspi.NewSnapshot(path, name, role, "", "")
		snapshot.BusName = webID(path).BusName
		snapshot.CharacterCount = len([]rune(reader[webID(path)]))
		result := atspi.TreeNode{Snapshot: snapshot}
		for _, child := range children {
			result.Children = append(result.Children, webID(child))
		}
		return result
	}
	card := node("/card", "Example Game 2 copies", "link", "/badge")
	card.Snapshot.ExplicitName = true
	tree, err := atspi.NewAccessibleTree(webID("/doc"), []atspi.TreeNode{
		node("/doc", "", "document web", "/heading", "/card", "/ordinary", "/after"),
		node("/heading", "Recent Games", "heading"), card, node("/badge", "", "static"),
		node("/ordinary", "Ordinary link", "link", "/ordinary_text"), node("/ordinary_text", "", "static"),
		node("/after", "After cards", "button"),
	})
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cursor.SyncFocus(ctx, webID("/heading")); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		command    DocumentCaretCommand
		path, text string
	}{
		{CaretNextLine, "/card", ""},
		{CaretNextCharacter, "/card", "x"},
		{CaretPreviousCharacter, "/card", "E"},
		{CaretNextWord, "/card", "Example "},
		{CaretNextWord, "/card", "Game "},
		{CaretNextLine, "/ordinary_text", "Ordinary link"},
		{CaretNextCharacter, "/ordinary_text", "r"},
		{CaretPreviousLine, "/card", ""},
		{CaretPreviousLine, "/heading", "Recent Games"},
	} {
		move, err := cursor.MoveCaret(ctx, reader, step.command)
		if err != nil || !move.Moved || move.Position.Object.ID() != webID(step.path) || move.Text != step.text {
			t.Fatalf("%v: %+v, %v; want %s %q", step.command, move, err, step.path, step.text)
		}
		if step.path == "/card" && move.Position.Snapshot.Name != "Example Game 2 copies" {
			t.Fatalf("lost card label: %+v", move.Position.Snapshot)
		}
	}
}

func TestDocumentCaretNamedLinkCharacterBoundaries(t *testing.T) {
	for _, nativeText := range []string{"", "2", "\ufffc"} {
		t.Run(fmt.Sprintf("native=%q", nativeText), func(t *testing.T) {
			reader := caretTextReader{webID("/text"): nativeText, webID("/next"): "."}
			cursor := newCaretTextCursor(t, reader)
			ctx := context.Background()
			ref, err := cursor.tree.Reference(webID("/text"))
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := cursor.tree.Resolve(ref)
			if err != nil {
				t.Fatal(err)
			}
			snapshot.Role, snapshot.Name, snapshot.ExplicitName = "link", "É猫 Info", true
			if err := cursor.tree.Replace(webID("/doc"), []atspi.TreeNode{
				{Snapshot: atspi.Snapshot{BusName: webID("/doc").BusName, Path: "/doc", Role: "document web"}, Children: []atspi.ObjectID{webID("/text"), webID("/next")}},
				{Snapshot: snapshot},
				{Snapshot: atspi.Snapshot{BusName: webID("/next").BusName, Path: "/next", Role: "static", CharacterCount: 1}},
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := cursor.SyncFocus(ctx, webID("/text")); err != nil {
				t.Fatal(err)
			}
			for _, step := range []struct {
				command DocumentCaretCommand
				text    string
				offset  int
			}{
				{CaretNextCharacter, "猫", 1},
				{CaretPreviousCharacter, "É", 0},
				{CaretNextCharacter, "猫", 1},
				{CaretNextCharacter, " ", 2},
				{CaretNextCharacter, "I", 3},
				{CaretNextCharacter, "n", 4},
				{CaretNextCharacter, "f", 5},
				{CaretNextCharacter, "o", 6},
				{CaretNextCharacter, ".", 0},
				{CaretPreviousCharacter, "o", 6},
				{CaretPreviousWord, "Info", 3},
				{CaretPreviousWord, "É猫 ", 0},
				{CaretLineEnd, "o", 6},
				{CaretLineStart, "É", 0},
			} {
				move, err := cursor.MoveCaret(ctx, reader, step.command)
				if err != nil || !move.Moved || move.Text != step.text || move.Position.Offset != step.offset {
					t.Fatalf("%v: %+v, %v; want %q at %d", step.command, move, err, step.text, step.offset)
				}
			}
			navigator := &boundaryNavigator{fakeCapturer: &fakeCapturer{}, caretTextReader: reader}
			worker, err := NewWorker(navigator, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			worker.SyncFocus(webID("/text"))
			for index, want := range []string{"猫", " "} {
				result, _ := worker.moveDocumentCaret(ctx, cursor, CaretNextCharacter, 0, 0)
				if result.Err != nil || result.CaretErr != nil || result.DocumentCaretText != want ||
					result.DocumentPosition.Offset != index+1 || navigator.offset != 0 || navigator.position != result.DocumentPosition.Object {
					t.Fatalf("label offset changed native anchor or lost review progress: %+v; native offset=%d", result, navigator.offset)
				}
			}
		})
	}
}

func TestDocumentCaretKeepsDocumentFocusAfterTopLeafIsRemoved(t *testing.T) {
	reader := caretTextReader{webID("/first"): "First", webID("/next"): "Next"}
	document := atspi.NewSnapshot("/doc", "", "document web", "", "")
	document.BusName = webID("/doc").BusName
	first := atspi.NewSnapshot("/first", "", "static", "", "")
	first.BusName, first.CharacterCount = document.BusName, 5
	next := atspi.NewSnapshot("/next", "", "static", "", "")
	next.BusName, next.CharacterCount = document.BusName, 4
	tree, err := atspi.NewAccessibleTree(webID("/doc"), []atspi.TreeNode{
		{Snapshot: document, Children: []atspi.ObjectID{webID("/first"), webID("/next")}},
		{Snapshot: first}, {Snapshot: next},
	})
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
		t.Fatal(err)
	}
	start, err := cursor.MoveCaret(ctx, reader, CaretDocumentStart)
	if err != nil || start.Position.Object.ID() != webID("/first") {
		t.Fatalf("top of document: %+v, %v", start, err)
	}
	if err := tree.Replace(webID("/doc"), []atspi.TreeNode{
		{Snapshot: document, Children: []atspi.ObjectID{webID("/next")}},
		{Snapshot: next},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
		t.Fatalf("stable document focus lost: %v", err)
	}
	move, err := cursor.MoveCaret(ctx, reader, CaretNextCharacter)
	if err != nil || !move.Moved || move.Text != "N" || move.Position.Object.ID() != webID("/next") {
		t.Fatalf("arrow after removed top leaf: %+v, %v", move, err)
	}
}

func TestDocumentCaretPreviousLineSkipsPlaceholderBackwards(t *testing.T) {
	reader := caretTextReader{webID("/text"): "A", webID("/next"): "\ufffc\nB"}
	cursor := newCaretTextCursor(t, reader)
	ctx := context.Background()
	end, err := cursor.MoveCaret(ctx, reader, CaretDocumentEnd)
	if err != nil || end.Text != "B" {
		t.Fatalf("document end: %+v, %v", end, err)
	}
	previous, err := cursor.MoveCaret(ctx, reader, CaretPreviousLine)
	if err != nil || !previous.Moved || previous.Text != "A" {
		t.Fatalf("previous line across placeholder: %+v, %v", previous, err)
	}
}

func TestDocumentCaretWordDirectionAndWhitespace(t *testing.T) {
	reader := caretTextReader{webID("/text"): "Alpha beta  猫", webID("/next"): "Next"}
	cursor := newCaretTextCursor(t, reader)
	ctx := context.Background()
	// Python nextContext/previousContext starts one character away, skips
	// whitespace, and then chooses the containing word, even on reversal.
	for _, step := range []struct {
		command DocumentCaretCommand
		path    string
		offset  int
		text    string
	}{
		{CaretNextWord, "/text", 5, "Alpha "},
		{CaretNextWord, "/text", 11, "beta  "},
		{CaretPreviousWord, "/text", 6, "beta  "},
		{CaretPreviousWord, "/text", 0, "Alpha "},
		{CaretNextWord, "/text", 5, "Alpha "},
		{CaretNextWord, "/text", 11, "beta  "},
		{CaretNextWord, "/text", 13, "猫"},
		{CaretNextWord, "/next", 4, "Next"},
		{CaretPreviousCharacter, "/next", 3, "t"},
		{CaretPreviousWord, "/next", 0, "Next"},
		{CaretPreviousWord, "/text", 12, "猫"},
	} {
		move, err := cursor.MoveCaret(ctx, reader, step.command)
		if err != nil || !move.Moved || move.Position.Object.ID() != webID(step.path) || move.Position.Offset != step.offset || move.Text != step.text {
			t.Fatalf("command %v: got %+v, %v; want %s:%d %q", step.command, move, err, step.path, step.offset, step.text)
		}
	}
}

type invalidWordReader struct {
	caretTextReader
	word atspi.DocumentCaretText
	err  error
}

func (reader invalidWordReader) ReadDocumentCaret(ctx context.Context, reference atspi.ObjectReference, offset int, unit atspi.DocumentCaretUnit) (atspi.DocumentCaretText, error) {
	if reference.ID() == webID("/text") && unit == atspi.DocumentCaretWord {
		return reader.word, reader.err
	}
	return reader.caretTextReader.ReadDocumentCaret(ctx, reference, offset, unit)
}

func TestDocumentCaretWordAcrossInvalidEmojiRange(t *testing.T) {
	text := caretTextReader{webID("/text"): "🧻", webID("/next"): "After emoji"}
	for _, test := range []struct {
		name string
		word atspi.DocumentCaretText
	}{
		{"negative end", atspi.DocumentCaretText{Start: 0, End: -1, Text: "�", CharacterCount: 1}},
		{"empty range", atspi.DocumentCaretText{CharacterCount: 1}},
		{"range outside text", atspi.DocumentCaretText{Start: 0, End: 2, Text: "�", CharacterCount: 1}},
		{"empty text", atspi.DocumentCaretText{Start: 0, End: 1, CharacterCount: 1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := invalidWordReader{caretTextReader: text, word: test.word}
			cursor := newCaretTextCursor(t, text)
			ctx := context.Background()
			if _, err := cursor.MoveCaret(ctx, reader, CaretDocumentEnd); err != nil {
				t.Fatal(err)
			}
			for _, step := range []struct {
				command DocumentCaretCommand
				path    string
				offset  int
				text    string
			}{
				{CaretPreviousWord, "/next", 6, "emoji"},
				{CaretPreviousWord, "/next", 0, "After "},
				{CaretPreviousWord, "/text", 0, "🧻"},
				{CaretNextWord, "/next", 5, "After "},
				{CaretPreviousWord, "/next", 0, "After "},
				{CaretPreviousWord, "/text", 0, "🧻"},
			} {
				move, err := cursor.MoveCaret(ctx, reader, step.command)
				if err != nil || !move.Moved || move.Position.Object.ID() != webID(step.path) || move.Position.Offset != step.offset || move.Text != step.text {
					t.Fatalf("%v: got %+v, %v; want %s:%d %q", step.command, move, err, step.path, step.offset, step.text)
				}
			}
		})
	}
}

func TestDocumentCaretWordPreservesNativeErrors(t *testing.T) {
	text := caretTextReader{webID("/text"): "🧻🧻", webID("/next"): "After"}
	for _, nativeErr := range []error{atspi.ErrStaleObject, context.Canceled, atspi.ErrNoDocumentCaret} {
		reader := invalidWordReader{caretTextReader: text, err: nativeErr}
		cursor := newCaretTextCursor(t, text)
		move, err := cursor.MoveCaret(context.Background(), reader, CaretNextWord)
		if !errors.Is(err, nativeErr) || move.Moved {
			t.Fatalf("native error %v: got %+v, %v", nativeErr, move, err)
		}
	}
}

func TestDocumentCaretContinuesFromStructuralHeading(t *testing.T) {
	reader := caretTextReader{
		webID("/first_text"):  "First heading",
		webID("/old_text"):    "Old position",
		webID("/second_text"): "Second heading",
		webID("/next_text"):   "Text after second heading",
	}
	node := func(path, role string, children ...string) atspi.TreeNode {
		snapshot := atspi.NewSnapshot(path, path, role, "", "")
		snapshot.BusName = webID(path).BusName
		snapshot.CharacterCount = utf8.RuneCountInString(reader[webID(path)])
		if role == "heading" {
			snapshot.HeadingLevel = 2
		}
		result := atspi.TreeNode{Snapshot: snapshot}
		for _, child := range children {
			result.Children = append(result.Children, webID(child))
		}
		return result
	}
	tree, err := atspi.NewAccessibleTree(webID("/root"), []atspi.TreeNode{
		node("/root", "frame", "/doc"),
		node("/doc", "document web", "/first", "/old", "/second", "/next"),
		node("/first", "heading", "/first_text"),
		node("/first_text", "static"),
		node("/old", "paragraph", "/old_text"),
		node("/old_text", "static"),
		node("/second", "heading", "/second_text"),
		node("/second_text", "static"),
		node("/next", "paragraph", "/next_text"),
		node("/next_text", "static"),
	})
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := cursor.SyncFocus(ctx, webID("/old_text")); err != nil {
		t.Fatal(err)
	}
	jump, err := cursor.Move(ctx, DocumentHeading, 0, false)
	if err != nil || jump.Position.Object.ID() != webID("/second") {
		t.Fatalf("heading jump = %+v, %v", jump, err)
	}
	line, err := cursor.MoveCaret(ctx, reader, CaretNextLine)
	if err != nil || !line.Moved || line.Text != "Text after second heading" {
		t.Fatalf("Down after heading = %+v, %v", line, err)
	}
	if _, err := cursor.SyncFocus(ctx, webID("/next_text")); err != nil {
		t.Fatal(err)
	}
	character, err := cursor.MoveCaret(ctx, reader, CaretNextCharacter)
	if err != nil || character.Text != "e" || character.Position.Offset != 1 {
		t.Fatalf("Right after line = %+v, %v", character, err)
	}
	start, err := cursor.MoveCaret(ctx, reader, CaretDocumentStart)
	if err != nil || start.Text != "First heading" || start.Position.Object.ID() != webID("/first_text") {
		t.Fatalf("Ctrl+Home = %+v, %v", start, err)
	}
}

// A heading whose text lives in an embedded link child (YouTube cards):
// structural navigation already announced the whole heading, so Down must
// leave the heading instead of landing on its link and repeating the title.
func TestDocumentCaretContinuesFromStructuralLinkedHeading(t *testing.T) {
	reader := caretTextReader{
		webID("/first_text"):  "First heading",
		webID("/old_text"):    "Old position",
		webID("/second"):      "\ufffc",
		webID("/second_link"): "Second heading",
		webID("/next_text"):   "Text after second heading",
	}
	node := func(path, role string, children ...string) atspi.TreeNode {
		snapshot := atspi.NewSnapshot(path, path, role, "", "")
		snapshot.BusName = webID(path).BusName
		snapshot.CharacterCount = utf8.RuneCountInString(reader[webID(path)])
		if role == "heading" {
			snapshot.HeadingLevel = 2
		}
		result := atspi.TreeNode{Snapshot: snapshot}
		for _, child := range children {
			result.Children = append(result.Children, webID(child))
		}
		return result
	}
	second := node("/second", "heading", "/second_link")
	second.Snapshot.TextChildren = []atspi.TextChild{{Offset: 0, Child: webID("/second_link")}}
	// Chromium exposes the card link as an explicitly named whole stop with
	// no native text of its own (native_text_end=0 in the live log).
	link := node("/second_link", "link")
	link.Snapshot.Name = "Second heading"
	link.Snapshot.ExplicitName = true
	link.Snapshot.CharacterCount = 0
	link.Snapshot.Focusable = true
	tree, err := atspi.NewAccessibleTree(webID("/root"), []atspi.TreeNode{
		node("/root", "frame", "/doc"),
		node("/doc", "document web", "/first", "/old", "/second", "/next"),
		node("/first", "heading", "/first_text"),
		node("/first_text", "static"),
		node("/old", "paragraph", "/old_text"),
		node("/old_text", "static"),
		second, link,
		node("/next", "paragraph", "/next_text"),
		node("/next_text", "static"),
	})
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := cursor.SyncFocus(ctx, webID("/old_text")); err != nil {
		t.Fatal(err)
	}
	jump, err := cursor.Move(ctx, DocumentHeading, 0, false)
	if err != nil || jump.Position.Object.ID() != webID("/second") {
		t.Fatalf("heading jump = %+v, %v", jump, err)
	}
	line, err := cursor.MoveCaret(ctx, reader, CaretNextLine)
	if err != nil || !line.Moved || line.Text != "Text after second heading" || line.Position.Object.ID() != webID("/next_text") {
		t.Fatalf("Down after linked heading = %+v, %v; want the following line, not the heading link again", line, err)
	}
	jump, err = cursor.Move(ctx, DocumentHeading, 0, true)
	if err != nil || jump.Position.Object.ID() != webID("/second") {
		t.Fatalf("heading jump back = %+v, %v", jump, err)
	}
	line, err = cursor.MoveCaret(ctx, reader, CaretPreviousLine)
	if err != nil || !line.Moved || line.Text != "Old position" || line.Position.Object.ID() != webID("/old_text") {
		t.Fatalf("Up after linked heading = %+v, %v", line, err)
	}
}

// Text inserted past the caret boundary after capture (signalled by text
// invalidation of a node that had no captured caret range) must report
// staleness at the boundary instead of silently reporting "end of
// document" forever. The live-read move itself stays tolerant.
func TestDocumentCaretBoundaryReportsInsertionPastBoundary(t *testing.T) {
	ctx := context.Background()
	reader := caretTextReader{webID("/text"): "Only line"}
	cursor := newCaretTextCursor(t, reader)
	if move, err := cursor.MoveCaret(ctx, reader, CaretNextLine); err != nil || move.Moved {
		t.Fatalf("clean boundary = %+v, %v; want unmoved without error", move, err)
	}
	cursor.tree.InvalidateText(webID("/next"))
	move, err := cursor.MoveCaret(ctx, reader, CaretNextLine)
	if !errors.Is(err, atspi.ErrStaleText) || move.Moved {
		t.Fatalf("boundary after insertion = %+v, %v; want stale text error for recapture", move, err)
	}
}

// The same applies when the captured document has no caret ranges at all:
// text appearing after capture must not keep reporting an empty document.
func TestDocumentCaretEmptyRangesReportInsertedText(t *testing.T) {
	ctx := context.Background()
	reader := caretTextReader{}
	cursor := newCaretTextCursor(t, reader)
	if move, err := cursor.MoveCaret(ctx, reader, CaretNextLine); err != nil || move.Moved {
		t.Fatalf("clean empty document = %+v, %v; want unmoved without error", move, err)
	}
	cursor.tree.InvalidateText(webID("/next"))
	move, err := cursor.MoveCaret(ctx, reader, CaretNextLine)
	if !errors.Is(err, atspi.ErrStaleText) || move.Moved {
		t.Fatalf("empty document after insertion = %+v, %v; want stale text error for recapture", move, err)
	}
}

type proofingCaretReader struct{ caretTextReader }

func (reader proofingCaretReader) ReadDocumentCaret(ctx context.Context, ref atspi.ObjectReference, offset int, unit atspi.DocumentCaretUnit) (atspi.DocumentCaretText, error) {
	text, err := reader.caretTextReader.ReadDocumentCaret(ctx, ref, offset, unit)
	text.Misspelled, text.GrammarError = true, true
	return text, err
}

func TestDocumentCaretPropagatesProofingMetadata(t *testing.T) {
	text := caretTextReader{webID("/text"): "Correct incorrect\nNext line"}
	for _, command := range []DocumentCaretCommand{CaretNextCharacter, CaretNextWord, CaretReadLine, CaretNextLine} {
		cursor := newCaretTextCursor(t, text)
		move, err := cursor.MoveCaret(context.Background(), proofingCaretReader{text}, command)
		if err != nil || !move.Moved || !move.Misspelled || !move.GrammarError {
			t.Fatalf("%v: %+v %v", command, move, err)
		}
	}
}
