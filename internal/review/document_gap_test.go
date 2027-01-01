// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// Word and character moves, and Read All's first read followed by the next
// line, also continue from the gap without skipping or repeating text.
func TestDocumentGapRecoveryOtherForwardCommands(t *testing.T) {
	ctx := context.Background()
	reader := caretTextReader{webID("/before"): "Before text", webID("/removed"): "Removed text", webID("/after"): "After text",
		webID("/later"): "Later text"}
	node := func(path, role string, children ...string) atspi.TreeNode {
		result := atspi.TreeNode{Snapshot: atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role,
			Name: reader[webID(path)], CharacterCount: len(reader[webID(path)])}}
		for _, child := range children {
			result.Children = append(result.Children, webID(child))
		}
		return result
	}
	page := func(removed bool) []atspi.TreeNode {
		children := []string{"/one", "/two", "/three"}
		if removed {
			children = []string{"/one", "/three"}
		}
		nodes := []atspi.TreeNode{node("/doc", "document web", "/feed", "/later"), node("/feed", "section", children...),
			node("/one", "paragraph", "/before"), node("/before", "static"),
			node("/three", "paragraph", "/after"), node("/after", "static"), node("/later", "static")}
		if !removed {
			nodes = append(nodes, node("/two", "paragraph", "/removed"), node("/removed", "static"))
		}
		return nodes
	}
	for _, test := range []struct {
		name     string
		commands []DocumentCaretCommand
		want     []string
	}{
		{"word", []DocumentCaretCommand{CaretNextWord}, []string{"After "}},
		{"character", []DocumentCaretCommand{CaretNextCharacter}, []string{"A"}},
		{"read line then next line", []DocumentCaretCommand{CaretReadLine, CaretNextLine}, []string{"After text", "Later text"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree, err := atspi.NewAccessibleTree(webID("/doc"), page(false))
			if err != nil {
				t.Fatal(err)
			}
			cursor, _ := NewDocumentCursor(tree)
			if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"Before text", "Removed text"} {
				if move, err := cursor.MoveCaret(ctx, reader, CaretNextLine); err != nil || move.Text != want {
					t.Fatalf("reading toward the removed text: %+v, %v", move, err)
				}
			}
			if err := tree.Replace(webID("/doc"), page(true)); err != nil {
				t.Fatal(err)
			}
			if _, recovery, err := cursor.syncFocus(ctx, webID("/doc")); err != nil || recovery != "removed-gap" {
				t.Fatalf("recovery = %q, %v", recovery, err)
			}
			for index, command := range test.commands {
				move, err := cursor.MoveCaret(ctx, reader, command)
				if err != nil || move.Text != test.want[index] {
					t.Fatalf("%s from the gap = %q moved=%v err=%v, want %q", command, move.Text, move.Moved, err, test.want[index])
				}
			}
		})
	}
}

// Removing the final branch directly below a document root leaves a position
// after the last surviving line. Caret movement stops there going forward
// and visits the last surviving line, word or character going backward.
func TestDocumentGapAtDocumentEnd(t *testing.T) {
	ctx := context.Background()
	reader := caretTextReader{webID("/head"): "First title", webID("/body"): "Last text", webID("/gone"): "Removed text"}
	node := func(path, role string, children ...string) atspi.TreeNode {
		n := atspi.TreeNode{Snapshot: atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role,
			Name: reader[webID(path)], CharacterCount: len(reader[webID(path)])}}
		for _, child := range children {
			n.Children = append(n.Children, webID(child))
		}
		return n
	}
	page := func(removed bool) []atspi.TreeNode {
		root := node("/doc", "document web", "/one")
		root.Snapshot.Focusable = true
		nodes := []atspi.TreeNode{root, node("/one", "article", "/head", "/body"),
			node("/head", "heading"), node("/body", "paragraph")}
		if !removed {
			nodes[0].Children = append(nodes[0].Children, webID("/two"))
			nodes = append(nodes, node("/two", "article", "/gone"), node("/gone", "paragraph"))
		}
		return nodes
	}
	for _, test := range []struct {
		name               string
		caret              DocumentCaretCommand
		heading, backwards bool
		want               string
	}{
		{name: "forward line", caret: CaretNextLine},
		{name: "read all at end", caret: CaretReadLine},
		{name: "backward line", caret: CaretPreviousLine, want: "Last text"},
		{name: "backward word", caret: CaretPreviousWord, want: "text"},
		{name: "backward character", caret: CaretPreviousCharacter, want: "t"},
		{name: "forward heading wraps", heading: true},
		{name: "backward heading", heading: true, backwards: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree, err := atspi.NewAccessibleTree(webID("/doc"), page(false))
			if err != nil {
				t.Fatal(err)
			}
			cursor, _ := NewDocumentCursor(tree)
			if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"First title", "Last text", "Removed text"} {
				move, err := cursor.MoveCaret(ctx, reader, CaretNextLine)
				if err != nil || !move.Moved || move.Text != want {
					t.Fatalf("reading before removal: %+v, %v", move, err)
				}
			}
			if err := tree.Replace(webID("/doc"), page(true)); err != nil {
				t.Fatal(err)
			}
			if _, recovery, err := cursor.syncFocus(ctx, webID("/doc")); err != nil || recovery != "removed-gap" {
				t.Fatalf("recovery = %q, %v", recovery, err)
			}
			if test.heading {
				move, err := cursor.Move(ctx, DocumentHeading, 0, test.backwards)
				if err != nil || !move.Moved || move.Position.Object.ID() != webID("/head") || move.Wrapped == test.backwards {
					t.Fatalf("heading from gap = %+v, %v", move, err)
				}
				return
			}
			move, err := cursor.MoveCaret(ctx, reader, test.caret)
			if err != nil || move.Moved != (test.want != "") || move.Text != test.want || test.caret == CaretPreviousLine && move.Position.Offset != 0 {
				t.Fatalf("caret from gap = %+v, %v; want %q", move, err, test.want)
			}
		})
	}
}
