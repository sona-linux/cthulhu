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
