// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"errors"
	"testing"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// containerCursor builds a page with a nested list, text after it in the same
// object, and a landmark which ends the page.
func containerCursor(t *testing.T) (*DocumentCursor, caretTextReader) {
	t.Helper()
	reader := caretTextReader{
		webID("/intro"): "Introduction", webID("/a"): "Item A", webID("/b"): "Item B", webID("/inner"): "Inner item",
		webID("/c"): "Item C", webID("/after"): "After the list", webID("/last"): "Contact us", webID("/end"): "Copyright",
	}
	node := func(path, role string, children ...string) atspi.TreeNode {
		snapshot := atspi.NewSnapshot(path, "", role, "", "")
		snapshot.BusName = webID(path).BusName
		snapshot.CharacterCount = utf8.RuneCountInString(reader[webID(path)])
		result := atspi.TreeNode{Snapshot: snapshot}
		for _, child := range children {
			result.Children = append(result.Children, webID(child))
		}
		return result
	}
	tree, err := atspi.NewAccessibleTree(webID("/doc"), []atspi.TreeNode{
		node("/doc", "document web", "/intro", "/list", "/after", "/footer"),
		node("/intro", "paragraph"),
		node("/list", "list", "/a", "/b", "/nested", "/c"),
		node("/a", "list item"), node("/b", "list item"),
		node("/nested", "list", "/inner"), node("/inner", "list item"),
		node("/c", "list item"),
		node("/after", "paragraph"),
		node("/footer", "landmark", "/last", "/end"),
		node("/last", "paragraph"), node("/end", "paragraph"),
	})
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cursor.SyncFocus(t.Context(), webID("/doc")); err != nil {
		t.Fatal(err)
	}
	return cursor, reader
}

func TestContainerCommandsReachStartAndPassEnd(t *testing.T) {
	cursor, reader := containerCursor(t)
	for index, step := range []struct {
		command DocumentCaretCommand
		text    string
		err     error
	}{
		{CaretDocumentStart, "Introduction", nil},
		{CaretContainerStart, "", ErrNotInContainer},
		{CaretContainerEnd, "", ErrNotInContainer},
		// A failed command leaves the position alone.
		{CaretNextLine, "Item A", nil},
		{CaretNextLine, "Item B", nil},
		{CaretContainerStart, "Item A", nil},
		{CaretContainerStart, "Item A", nil},
		{CaretNextLine, "Item B", nil},
		{CaretNextLine, "Inner item", nil},
		// The nearest container comes first, then the one around it.
		{CaretContainerEnd, "Item C", nil},
		{CaretContainerEnd, "After the list", nil},
		{CaretNextLine, "Contact us", nil},
		// Nothing follows the last container, so its last line is read.
		{CaretContainerEnd, "Copyright", nil},
		{CaretContainerStart, "Contact us", nil},
	} {
		move, err := cursor.MoveCaret(t.Context(), reader, step.command)
		if !errors.Is(err, step.err) || err != nil && step.err == nil {
			t.Fatalf("step %d %s: %v", index, step.command, err)
		}
		if step.err == nil && (!move.Moved || move.Text != step.text) {
			t.Fatalf("step %d %s: moved %v to %q, want %q", index, step.command, move.Moved, move.Text, step.text)
		}
	}
}

func TestContainerEndContinuesInSurroundingText(t *testing.T) {
	// The enclosing object's text resumes after the embedded list, although
	// the enclosing object itself comes first in the tree.
	reader := caretTextReader{webID("/body"): "Before \ufffc after.", webID("/item"): "Only item"}
	node := func(path, role string, children ...string) atspi.TreeNode {
		snapshot := atspi.NewSnapshot(path, "", role, "", "")
		snapshot.BusName = webID(path).BusName
		snapshot.CharacterCount = utf8.RuneCountInString(reader[webID(path)])
		result := atspi.TreeNode{Snapshot: snapshot}
		for _, child := range children {
			result.Children = append(result.Children, webID(child))
		}
		return result
	}
	body := node("/body", "section", "/list")
	body.Snapshot.TextChildren = []atspi.TextChild{{Offset: 7, Child: webID("/list")}}
	tree, err := atspi.NewAccessibleTree(webID("/doc"), []atspi.TreeNode{
		node("/doc", "document web", "/body"), body, node("/list", "list", "/item"), node("/item", "list item"),
	})
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cursor.SyncFocus(t.Context(), webID("/item")); err != nil {
		t.Fatal(err)
	}
	move, err := cursor.MoveCaret(t.Context(), reader, CaretContainerEnd)
	if err != nil || move.Text != " after." || move.Position.Object.ID() != webID("/body") {
		t.Fatalf("move = %+v, %v", move, err)
	}
}
