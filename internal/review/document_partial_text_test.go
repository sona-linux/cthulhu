// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// A page rebuilding its lines can be captured with only some of them. The
// caret must wait for the rest instead of starting the paragraph again.
func TestDocumentCaretAwaitsPartlyCapturedText(t *testing.T) {
	const length = 6
	page := func(generation string, lines int) []atspi.TreeNode {
		paragraph := atspi.TreeNode{Snapshot: atspi.Snapshot{BusName: webID("/doc").BusName, Path: "/paragraph", Role: "paragraph", CharacterCount: 3 * length}}
		nodes := []atspi.TreeNode{{Snapshot: atspi.Snapshot{BusName: webID("/doc").BusName, Path: "/doc", Role: "document web"},
			Children: []atspi.ObjectID{webID("/paragraph")}}, paragraph}
		for line := range lines {
			path := fmt.Sprintf("/%s%d", generation, line+1)
			nodes[1].Children = append(nodes[1].Children, webID(path))
			nodes = append(nodes, atspi.TreeNode{Snapshot: atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: "static", CharacterCount: length}})
		}
		return nodes
	}
	reader := caretTextReader{}
	for line := 1; line <= 3; line++ {
		reader[webID(fmt.Sprintf("/old%d", line))] = fmt.Sprintf("Line %d", line)
		reader[webID(fmt.Sprintf("/new%d", line))] = fmt.Sprintf("Line %d", line)
	}
	ctx := context.Background()
	tree, err := atspi.NewAccessibleTree(webID("/doc"), page("old", 3))
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Line 1", "Line 2"} {
		if move, err := cursor.MoveCaret(ctx, reader, CaretNextLine); err != nil || move.Text != want {
			t.Fatalf("got %q, %v; want %q", move.Text, err, want)
		}
	}
	if err := tree.Replace(webID("/doc"), page("new", 1)); err != nil {
		t.Fatal(err)
	}
	cursor.setAwaitText(true)
	if _, recovery, err := cursor.syncFocus(ctx, webID("/doc")); !errors.Is(err, atspi.ErrIncompleteTree) {
		t.Fatalf("partial text recovered as %q, %v", recovery, err)
	}
	if err := tree.Replace(webID("/doc"), page("new", 3)); err != nil {
		t.Fatal(err)
	}
	if _, recovery, err := cursor.syncFocus(ctx, webID("/doc")); err != nil || recovery != "replaced-text-child-index" {
		t.Fatalf("complete text recovered as %q, %v", recovery, err)
	}
	if move, err := cursor.MoveCaret(ctx, reader, CaretNextLine); err != nil || move.Text != "Line 3" {
		t.Fatalf("got %q, %v; want Line 3", move.Text, err)
	}

	// Once no recapture can follow, the command must still get an answer.
	if err := tree.Replace(webID("/doc"), page("old", 1)); err != nil {
		t.Fatal(err)
	}
	cursor.setAwaitText(false)
	if _, recovery, err := cursor.syncFocus(ctx, webID("/doc")); err != nil || recovery != "surviving-parent" {
		t.Fatalf("last attempt recovered as %q, %v", recovery, err)
	}
}

// Going back in history can focus a page before its content is captured. The
// remembered place must survive until the content is there.
func TestDocumentBookmarkWaitsForPageContent(t *testing.T) {
	page := func(headings int) []atspi.TreeNode {
		nodes := []atspi.TreeNode{{Snapshot: atspi.Snapshot{BusName: webID("/doc").BusName, Path: "/doc", Role: "document web"}}}
		for heading := 1; heading <= headings; heading++ {
			path := fmt.Sprintf("/heading%d", heading)
			nodes[0].Children = append(nodes[0].Children, webID(path))
			nodes = append(nodes, atspi.TreeNode{Snapshot: atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: "heading",
				Name: fmt.Sprintf("Heading %d", heading)}})
		}
		return nodes
	}
	for _, moved := range []bool{false, true} {
		t.Run(fmt.Sprintf("moved=%t", moved), func(t *testing.T) {
			ctx := context.Background()
			tree, err := atspi.NewAccessibleTree(webID("/doc"), page(1))
			if err != nil {
				t.Fatal(err)
			}
			cursor, err := NewDocumentCursor(tree)
			if err != nil {
				t.Fatal(err)
			}
			tab := webID("/tab")
			tree.SetDocumentPage(atspi.DocumentPage{Tab: tab, URI: [32]byte{1}})
			cursor.bookmark = documentBookmark{page: tree.DocumentPage(), index: 2, origin: StructuralNavigation,
				signature: signatureForBookmark(page(2)[2].Snapshot)}
			if _, recovery, err := cursor.syncFocus(ctx, webID("/doc")); err != nil || recovery != "new-document" {
				t.Fatalf("early page: %q, %v", recovery, err)
			}
			want := "page-bookmark"
			if moved {
				if _, err := cursor.Move(ctx, DocumentHeading, 0, false); err != nil {
					t.Fatal(err)
				}
				want = "preserved"
			}
			if err := tree.Replace(webID("/doc"), page(3)); err != nil {
				t.Fatal(err)
			}
			if _, recovery, err := cursor.syncFocus(ctx, webID("/doc")); err != nil || recovery != want {
				t.Fatalf("full page: %q, %v; want %q", recovery, err, want)
			}
		})
	}
}
