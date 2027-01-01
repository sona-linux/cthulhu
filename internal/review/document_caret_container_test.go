// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"testing"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

func TestDocumentCaretReadsFieldsInsideNamedClickableContainer(t *testing.T) {
	reader := caretTextReader{webID("/before"): "Before", webID("/letter"): "A", webID("/after"): "After"}
	node := func(path, role, name string, count int, children ...string) atspi.TreeNode {
		snapshot := atspi.NewSnapshot(path, name, role, "", "")
		snapshot.BusName, snapshot.CharacterCount = webID(path).BusName, count
		result := atspi.TreeNode{Snapshot: snapshot}
		for _, child := range children {
			result.Children = append(result.Children, webID(child))
		}
		return result
	}
	container := node("/row", "section", "Completed row", 2, "/dragger", "/cells")
	container.Snapshot.SupportsClick, container.Snapshot.ExplicitName, container.Snapshot.Focusable = true, true, true
	container.Snapshot.TextChildren = []atspi.TextChild{{Offset: 0, Child: webID("/dragger")}, {Offset: 1, Child: webID("/cells")}}
	entry := node("/letter", "entry", "Letter", 1)
	entry.Snapshot.Editable, entry.Snapshot.SensitiveKnown = true, true // Disabled fields can retain editable state.
	tree, err := atspi.NewAccessibleTree(webID("/doc"), []atspi.TreeNode{
		node("/doc", "document web", "", 0, "/before", "/row", "/after"),
		node("/before", "static", "", 6), container,
		node("/dragger", "button", "Reorder row", 0, "/icon"),
		node("/icon", "image", "Reorder icon", 0),
		node("/cells", "section", "", 0, "/letter", "/password"), entry,
		node("/password", "password text", "Secret", 0, "/secret"),
		node("/secret", "static", "Private fixture", 15),
		node("/after", "static", "", 5),
	})
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := cursor.SyncFocus(ctx, webID("/before")); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		command    DocumentCaretCommand
		path, text string
	}{
		{CaretNextLine, "/row", ""},
		{CaretNextCharacter, "/dragger", ""},
		{CaretNextCharacter, "/letter", "A"},
		{CaretReadLine, "/letter", "A"},
		{CaretNextLine, "/after", "After"},
		{CaretPreviousLine, "/letter", "A"},
		{CaretPreviousCharacter, "/dragger", ""},
		{CaretPreviousLine, "/row", ""},
		{CaretPreviousLine, "/before", "Before"},
	} {
		move, err := cursor.MoveCaret(ctx, reader, step.command)
		if err != nil || !move.Moved || move.Position.Object.ID() != webID(step.path) || move.Text != step.text {
			t.Fatalf("%s: object=%s text=%q moved=%t err=%v; want %s %q", step.command,
				move.Position.Object.ID().Path, move.Text, move.Moved, err, step.path, step.text)
		}
	}
}

// A social media post is often one focusable, clickable element whose label
// summarises the post. Its label is one stop, but the text inside it must keep
// ordinary visual lines: a mention link made of "@" and a name is part of the
// sentence it starts, not three separate lines.
func TestDocumentCaretJoinsLinesInsideNamedClickablePost(t *testing.T) {
	text := caretTextReader{
		webID("/before"): "Before", webID("/author"): "Author", webID("/space"): " ", webID("/time"): "9h",
		webID("/at"): "@", webID("/name"): "Username", webID("/rest"): " Sample post.", webID("/after"): "After",
	}
	reader := fragmentTextReader{caretTextReader: text, bounds: map[atspi.ObjectID]atspi.Rectangle{
		webID("/before"): {X: 0, Y: 0, Width: 60, Height: 18},
		webID("/author"): {X: 0, Y: 20, Width: 30, Height: 18}, webID("/space"): {X: 30, Y: 20, Width: 4, Height: 18},
		webID("/time"): {X: 34, Y: 20, Width: 20, Height: 18},
		webID("/at"):   {X: 0, Y: 40, Width: 10, Height: 18}, webID("/name"): {X: 10, Y: 40, Width: 60, Height: 18},
		webID("/rest"):  {X: 70, Y: 40, Width: 120, Height: 18},
		webID("/after"): {X: 0, Y: 60, Width: 40, Height: 18},
	}}
	node := func(path, role, name string, children ...string) atspi.TreeNode {
		snapshot := atspi.NewSnapshot(path, name, role, "", "")
		snapshot.BusName, snapshot.CharacterCount = webID(path).BusName, utf8.RuneCountInString(text[webID(path)])
		snapshot.Display = "inline"
		if role == "section" || role == "paragraph" {
			snapshot.HTMLTag, snapshot.Display = "div", "block"
		}
		result := atspi.TreeNode{Snapshot: snapshot}
		for _, child := range children {
			result.Children = append(result.Children, webID(child))
		}
		return result
	}
	post := node("/post", "section", "Author, @Username Sample post., 9h", "/info", "/content")
	post.Snapshot.SupportsClick, post.Snapshot.ExplicitName, post.Snapshot.Focusable = true, true, true
	tree, err := atspi.NewAccessibleTree(webID("/doc"), []atspi.TreeNode{
		node("/doc", "document web", "", "/before", "/post", "/after"),
		node("/before", "static", ""), post,
		node("/info", "section", "", "/who", "/space", "/time"),
		node("/who", "link", "", "/author"), node("/author", "static", ""),
		node("/space", "static", ""), node("/time", "static", ""),
		node("/content", "paragraph", "", "/mention", "/rest"),
		node("/mention", "link", "", "/at", "/name"),
		node("/at", "static", ""), node("/name", "static", ""), node("/rest", "static", ""),
		node("/after", "static", ""),
	})
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := cursor.SyncFocus(ctx, webID("/before")); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		command    DocumentCaretCommand
		path, text string
	}{
		{CaretNextLine, "/post", ""}, // The post's label is its own stop.
		{CaretNextLine, "/author", "Author 9h"},
		{CaretNextLine, "/at", "@Username Sample post."},
		{CaretNextLine, "/after", "After"},
		{CaretPreviousLine, "/at", "@Username Sample post."},
		{CaretPreviousLine, "/author", "Author 9h"},
		{CaretPreviousLine, "/post", ""},
		{CaretPreviousLine, "/before", "Before"},
	} {
		move, err := cursor.MoveCaret(ctx, reader, step.command)
		if err != nil || !move.Moved || move.Position.Object.ID() != webID(step.path) || move.Text != step.text {
			t.Fatalf("%s: object=%s text=%q moved=%t err=%v; want %s %q", step.command,
				move.Position.Object.ID().Path, move.Text, move.Moved, err, step.path, step.text)
		}
	}
}
