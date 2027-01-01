// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"strings"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// Chromium replaces changing text by removing the paragraph's text child and
// adding a new one. A capture between the two shows a paragraph with text but
// no child. Reading it, then moving once the child is back, must not read the
// same line again.
func TestDocumentCaretFollowsReturnedTextChild(t *testing.T) {
	text := func(path, role string, count int, children ...string) atspi.TreeNode {
		node := atspi.TreeNode{Snapshot: atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role, CharacterCount: count}}
		for _, child := range children {
			node.Children = append(node.Children, webID(child))
		}
		return node
	}
	page := func(split bool) []atspi.TreeNode {
		nodes := []atspi.TreeNode{
			text("/doc", "document web", 0, "/before", "/paragraph", "/after"),
			text("/before", "static", 10),
		}
		if split {
			nodes = append(nodes, text("/paragraph", "paragraph", 25, "/text"), text("/text", "static", 25))
		} else {
			nodes = append(nodes, text("/paragraph", "paragraph", 25))
		}
		return append(nodes, text("/after", "static", 21))
	}
	reader := caretTextReader{webID("/before"): "Statistics", webID("/paragraph"): "Current total 10231 units",
		webID("/text"): "Current total 10250 units", webID("/after"): "Following stable line"}
	for _, step := range []struct {
		name       string
		command    DocumentCaretCommand
		path, text string
	}{
		{"next line", CaretNextLine, "/after", "Following stable line"},
		{"previous line", CaretPreviousLine, "/before", "Statistics"},
		{"next character", CaretNextCharacter, "/text", "t"},
		{"previous character", CaretPreviousCharacter, "/text", "t"},
		{"line start", CaretLineStart, "/text", "C"},
		{"read line", CaretReadLine, "/text", " total 10250 units"},
	} {
		t.Run(step.name, func(t *testing.T) {
			ctx := context.Background()
			tree, err := atspi.NewAccessibleTree(webID("/doc"), page(false))
			if err != nil {
				t.Fatal(err)
			}
			cursor, err := NewDocumentCursor(tree)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := cursor.SyncFocus(ctx, webID("/before")); err != nil {
				t.Fatal(err)
			}
			if move, err := cursor.MoveCaret(ctx, reader, CaretNextLine); err != nil || move.Position.Object.ID() != webID("/paragraph") {
				t.Fatalf("paragraph: %s %q, %v", move.Position.Object.ID().Path, move.Text, err)
			}
			if move, err := cursor.MoveCaret(ctx, reader, CaretNextWord); err != nil || strings.TrimSpace(move.Text) != "Current" {
				t.Fatalf("word: %q, %v", move.Text, err)
			}
			if err := tree.Replace(webID("/doc"), page(true)); err != nil {
				t.Fatal(err)
			}
			move, err := cursor.MoveCaret(ctx, reader, step.command)
			if err != nil || !move.Moved || move.Position.Object.ID() != webID(step.path) || move.Text != step.text {
				t.Fatalf("got %s %q moved=%t, %v; want %s %q", move.Position.Object.ID().Path, move.Text, move.Moved, err, step.path, step.text)
			}
		})
	}
}
