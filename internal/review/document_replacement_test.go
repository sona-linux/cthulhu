// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"testing"
	"time"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

func TestDocumentCaretRecoversSingleReplacedTextChild(t *testing.T) {
	for _, kind := range []string{"single text", "multiple children", "editable", "replaced paragraph", "replaced document"} {
		t.Run(kind, func(t *testing.T) {
			reader := caretTextReader{webID("/old"): "Current total 10000 units", webID("/new"): "Current total 10001 units"}
			node := func(path, role string, children ...atspi.ObjectID) atspi.TreeNode {
				return atspi.TreeNode{Snapshot: atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role,
					CharacterCount: utf8.RuneCountInString(reader[webID(path)])}, Children: children}
			}
			nodes := []atspi.TreeNode{node("/doc", "document web", webID("/paragraph")),
				node("/paragraph", "paragraph", webID("/old")), node("/old", "static")}
			tree, err := atspi.NewAccessibleTree(webID("/doc"), nodes)
			if err != nil {
				t.Fatal(err)
			}
			cursor, _ := NewDocumentCursor(tree)
			ctx := context.Background()
			if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
				t.Fatal(err)
			}
			move, err := cursor.MoveCaret(ctx, reader, CaretNextLine)
			if err != nil || move.Text != reader[webID("/old")] {
				t.Fatalf("initial line = %+v, %v", move, err)
			}
			nodes[1].Children = []atspi.ObjectID{webID("/new")}
			nodes[2] = node("/new", "static")
			switch kind {
			case "multiple children":
				nodes[1].Children = append(nodes[1].Children, webID("/extra"))
				nodes = append(nodes, node("/extra", "static"))
			case "editable":
				nodes[1].Snapshot.Editable = true
			case "replaced paragraph":
				tree.Invalidate(webID("/paragraph"))
			case "replaced document":
				tree.Invalidate(webID("/doc"))
			}
			if err := tree.Replace(webID("/doc"), nodes); err != nil {
				t.Fatal(err)
			}
			position, recovery, err := cursor.sync_focus(ctx, webID("/doc"))
			if err != nil {
				t.Fatal(err)
			}
			if kind != "single text" {
				wantRecovery := "saved-object-missing"
				if kind == "replaced document" {
					wantRecovery = "document-replaced"
				} else if kind == "multiple children" {
					wantRecovery = "surviving-parent"
				}
				if recovery != wantRecovery {
					t.Fatalf("recovery = %q, want %q", recovery, wantRecovery)
				}
				if position.Object.ID() == webID("/new") {
					t.Fatal("ambiguous or replaced context inherited the old caret")
				}
				return
			}
			if recovery != "replaced-text-child" {
				t.Fatalf("replacement recovery = %q", recovery)
			}
			move, err = cursor.MoveCaret(ctx, reader, CaretNextCharacter)
			if err != nil || move.Text != "u" || move.Position.Offset != 1 || move.Position.Object.ID() != webID("/new") {
				t.Fatalf("Right after text replacement = %+v, %v", move, err)
			}
		})
	}
}

func TestDocumentRecoveryKeepsVirtualPlaceWhenNativeAnchorDisappears(t *testing.T) {
	ctx := context.Background()
	reader := caretTextReader{webID("/text"): "First paragraph", webID("/next"): "Selected paragraph"}
	cursor := newCaretTextCursor(t, reader)
	move, err := cursor.MoveCaret(ctx, reader, CaretNextLine)
	if err != nil || move.Position.Object.ID() != webID("/next") {
		t.Fatalf("select second paragraph: %+v, %v", move, err)
	}
	worker, _ := NewWorker(&readAllCapturer{tree: cursor.tree}, time.Second)
	worker.SyncFocus(webID("/text"))
	nodes := []atspi.TreeNode{
		{Snapshot: atspi.Snapshot{BusName: webID("/doc").BusName, Path: "/doc", Role: "document web"}, Children: []atspi.ObjectID{webID("/next")}},
		{Snapshot: atspi.Snapshot{BusName: webID("/next").BusName, Path: "/next", Role: "static", CharacterCount: len(reader[webID("/next")])}},
	}
	if err := cursor.tree.Replace(webID("/doc"), nodes); err != nil {
		t.Fatal(err)
	}
	result := Result{DocumentFocus: webID("/text")}
	if !worker.recoverCapturedDocumentFocus(cursor, cursor.tree, &result) {
		t.Fatal("removed native anchor was not recovered")
	}
	if _, err := cursor.SyncFocus(ctx, result.DocumentFocus); err != nil {
		t.Fatal(err)
	}
	move, err = cursor.MoveCaret(ctx, reader, CaretNextCharacter)
	if err != nil || move.Text != "e" || move.Position.Object.ID() != webID("/next") || move.Position.Offset != 1 {
		t.Fatalf("virtual position reset after native anchor removal: %+v, %v", move, err)
	}
}

func TestDocumentRecoveryUsesSurvivingContainerWithoutTransferringOffset(t *testing.T) {
	for _, command := range []DocumentCaretCommand{CaretNextLine, CaretPreviousLine} {
		t.Run(command.String(), func(t *testing.T) {
			ctx := context.Background()
			reader := caretTextReader{webID("/before"): "Previous paragraph", webID("/old"): "Old contents", webID("/new"): "Replacement contents"}
			node := func(path, role string, children ...atspi.ObjectID) atspi.TreeNode {
				return atspi.TreeNode{Snapshot: atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role,
					CharacterCount: len(reader[webID(path)])}, Children: children}
			}
			nodes := []atspi.TreeNode{node("/doc", "document web", webID("/before"), webID("/section")),
				node("/before", "static"), node("/section", "section", webID("/paragraph")),
				node("/paragraph", "paragraph", webID("/old")), node("/old", "static")}
			tree, err := atspi.NewAccessibleTree(webID("/doc"), nodes)
			if err != nil {
				t.Fatal(err)
			}
			cursor, _ := NewDocumentCursor(tree)
			cursor.SyncFocus(ctx, webID("/doc"))
			cursor.MoveCaret(ctx, reader, CaretNextLine)
			cursor.MoveCaret(ctx, reader, CaretNextLine)
			cursor.MoveCaret(ctx, reader, CaretNextWord)
			nodes[2].Children = []atspi.ObjectID{webID("/new")}
			nodes = append(nodes[:3], node("/new", "static"))
			if err := tree.Replace(webID("/doc"), nodes); err != nil {
				t.Fatal(err)
			}
			position, recovery, err := cursor.sync_focus(ctx, webID("/doc"))
			if err != nil || recovery != "surviving-parent" || position.Object.ID() != webID("/section") || position.Offset != 0 {
				t.Fatalf("container recovery: %+v, %s, %v", position, recovery, err)
			}
			move, err := cursor.MoveCaret(ctx, reader, command)
			want := "Replacement contents"
			if command == CaretPreviousLine {
				want = "Previous paragraph"
			}
			if err != nil || !move.Moved || move.Text != want {
				t.Fatalf("navigation after replacement: %+v, %v", move, err)
			}
		})
	}
}
