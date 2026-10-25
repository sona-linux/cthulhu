// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

func TestDocumentCaretDefersUnrelatedUpdatesUntilTraversed(t *testing.T) {
	for _, test := range []struct {
		name       string
		invalidate func(*atspi.AccessibleTree)
		want       error
	}{
		{"text", func(tree *atspi.AccessibleTree) { tree.InvalidateText(webID("/next")) }, atspi.ErrStaleText},
		{"semantics", func(tree *atspi.AccessibleTree) { tree.InvalidateSnapshot(webID("/next")) }, atspi.ErrStaleSnapshot},
		{"geometry", func(tree *atspi.AccessibleTree) { tree.InvalidateGeometry(webID("/next")) }, atspi.ErrStaleGeometry},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := caretTextReader{webID("/text"): "Alpha", webID("/next"): "Next"}
			cursor := newCaretTextCursor(t, reader)
			test.invalidate(cursor.tree)
			if _, err := cursor.SyncFocus(context.Background(), webID("/text")); err != nil {
				t.Fatal("unrelated update blocked focus synchronization", err)
			}
			move, err := cursor.MoveCaret(context.Background(), reader, CaretNextCharacter)
			if err != nil || !move.Moved || move.Text != "l" {
				t.Fatalf("local character move: %+v %v", move, err)
			}
			_, err = cursor.MoveCaret(context.Background(), reader, CaretNextLine)
			if !errors.Is(err, test.want) {
				t.Fatalf("dirty target read: %v, want %v", err, test.want)
			}
			if place := cursor.places[0]; place.object.ID() != webID("/text") || place.offset != 1 {
				t.Fatalf("failed move changed position: %+v", place)
			}
		})
	}
}

func TestDocumentCaretKeepsLocalTextThroughParentInsertion(t *testing.T) {
	reader := caretTextReader{webID("/text"): "Alpha", webID("/next"): "Next"}
	cursor := newCaretTextCursor(t, reader)
	cursor.tree.MarkChildrenChanged(webID("/doc"))
	move, err := cursor.MoveCaret(context.Background(), reader, CaretNextCharacter)
	if err != nil || !move.Moved || move.Text != "l" {
		t.Fatalf("parent insertion blocked live text: %+v %v", move, err)
	}
	if _, err := cursor.MoveCaret(context.Background(), reader, CaretNextLine); !errors.Is(err, atspi.ErrIncompleteTree) {
		t.Fatal("crossed stale child order", err)
	}
}

func TestDocumentStructuralMoveDefersUnrelatedBranch(t *testing.T) {
	nodes := []atspi.TreeNode{
		{Snapshot: atspi.Snapshot{BusName: webID("/doc").BusName, Path: "/doc", Role: "document web"}, Children: []atspi.ObjectID{webID("/one"), webID("/two"), webID("/later")}},
		{Snapshot: atspi.Snapshot{BusName: webID("/one").BusName, Path: "/one", Role: "heading", Name: "First"}},
		{Snapshot: atspi.Snapshot{BusName: webID("/two").BusName, Path: "/two", Role: "heading", Name: "Second"}},
		{Snapshot: atspi.Snapshot{BusName: webID("/later").BusName, Path: "/later", Role: "static", Name: "Later"}},
	}
	tree, err := atspi.NewAccessibleTree(webID("/doc"), nodes)
	if err != nil {
		t.Fatal(err)
	}
	cursor, _ := NewDocumentCursor(tree)
	if _, err := cursor.SyncFocus(context.Background(), webID("/one")); err != nil {
		t.Fatal(err)
	}
	tree.InvalidateText(webID("/later"))
	move, err := cursor.Move(context.Background(), DocumentHeading, 0, false)
	if err != nil || !move.Moved || move.Position.Object.ID() != webID("/two") {
		t.Fatalf("unrelated update blocked adjacent heading: %+v %v", move, err)
	}
	if _, err := cursor.Move(context.Background(), DocumentHeading, 0, false); !errors.Is(err, atspi.ErrStaleText) {
		t.Fatal("wrapped across dirty content", err)
	}
}
