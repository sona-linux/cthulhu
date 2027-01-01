// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"crypto/sha256"
	"errors"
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
			position, recovery, err := cursor.syncFocus(ctx, webID("/doc"))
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

// A ticking page (incremental game) recreates every text leaf under a
// surviving parent at once: sibling identities all change, but child count
// and order do not. Recovery must restore the same line so the next caret
// move progresses instead of restarting at the parent's first line forever.
func TestDocumentCaretRecoversRecreatedTextSiblings(t *testing.T) {
	ctx := context.Background()
	reader := caretTextReader{
		webID("/l1a"): "Counter one 100", webID("/l2a"): "Counter two 200", webID("/l3a"): "Counter three 300",
		webID("/l1b"): "Counter one 101", webID("/l2b"): "Counter two 201", webID("/l3b"): "Counter three 301",
		webID("/l1c"): "Counter one 102", webID("/l2c"): "Counter two 202", webID("/l3c"): "Counter three 302",
	}
	node := func(path, role string, children ...atspi.ObjectID) atspi.TreeNode {
		return atspi.TreeNode{Snapshot: atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role,
			CharacterCount: utf8.RuneCountInString(reader[webID(path)])}, Children: children}
	}
	generation := func(suffix string) []atspi.TreeNode {
		return []atspi.TreeNode{
			node("/doc", "document web", webID("/paragraph")),
			node("/paragraph", "paragraph", webID("/l1"+suffix), webID("/l2"+suffix), webID("/l3"+suffix)),
			node("/l1"+suffix, "static"), node("/l2"+suffix, "static"), node("/l3"+suffix, "static"),
		}
	}
	tree, err := atspi.NewAccessibleTree(webID("/doc"), generation("a"))
	if err != nil {
		t.Fatal(err)
	}
	cursor, _ := NewDocumentCursor(tree)
	if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
		t.Fatal(err)
	}
	if move, err := cursor.MoveCaret(ctx, reader, CaretNextLine); err != nil || move.Text != "Counter one 100" {
		t.Fatalf("first line = %+v, %v", move, err)
	}
	if move, err := cursor.MoveCaret(ctx, reader, CaretNextLine); err != nil || move.Text != "Counter two 200" ||
		move.Position.Object.ID() != webID("/l2a") {
		t.Fatalf("second line = %+v, %v", move, err)
	}
	if err := tree.Replace(webID("/doc"), generation("b")); err != nil {
		t.Fatal(err)
	}
	position, recovery, err := cursor.syncFocus(ctx, webID("/doc"))
	if err != nil {
		t.Fatal(err)
	}
	if position.Object.ID() != webID("/l2b") {
		t.Fatalf("recovery = %q onto %v, want recreated second line /l2b", recovery, position.Object.ID())
	}
	if move, err := cursor.MoveCaret(ctx, reader, CaretNextLine); err != nil || !move.Moved || move.Text != "Counter three 301" {
		t.Fatalf("line after tick = %+v, %v; caret did not progress", move, err)
	}
	if err := tree.Replace(webID("/doc"), generation("c")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cursor.syncFocus(ctx, webID("/doc")); err != nil {
		t.Fatal(err)
	}
	if move, err := cursor.MoveCaret(ctx, reader, CaretNextLine); err != nil || move.Moved {
		t.Fatalf("past last ticking line = %+v, %v; want boundary, not a repeat", move, err)
	}
}

// Every visible counter on a ticking page marks its text stale on each game
// tick. A caret move reads its target line live, so text staleness between
// caret and target (or on the current line) must not by itself force a
// recapture-and-retry cycle that a faster tick can always outrun.
// The text-leaf index recovery does not cover recreated controls: a game
// can rebuild a whole button row at once. The same bounded evidence (same
// generation-checked parent, every sibling retired, same child count)
// re-resolves the caret's button so the next move progresses instead of
// restarting at the row's container.
func TestDocumentCaretRecoversRecreatedChildByIndex(t *testing.T) {
	ctx := context.Background()
	reader := caretTextReader{}
	node := func(path, role, name string, children ...atspi.ObjectID) atspi.TreeNode {
		snapshot := atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role, Name: name}
		if role == "button" {
			snapshot.Focusable = true
		}
		return atspi.TreeNode{Snapshot: snapshot, Children: children}
	}
	generation := func(suffix string) []atspi.TreeNode {
		return []atspi.TreeNode{
			node("/doc", "document web", "", webID("/section")),
			node("/section", "section", "", webID("/b1"+suffix), webID("/b2"+suffix), webID("/b3"+suffix)),
			node("/b1"+suffix, "button", "Buy one"), node("/b2"+suffix, "button", "Buy two"), node("/b3"+suffix, "button", "Buy three"),
		}
	}
	tree, err := atspi.NewAccessibleTree(webID("/doc"), generation("a"))
	if err != nil {
		t.Fatal(err)
	}
	cursor, _ := NewDocumentCursor(tree)
	if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/b1a", "/b2a"} {
		move, err := cursor.MoveCaret(ctx, reader, CaretNextLine)
		if err != nil || !move.Moved || move.Position.Object.ID() != webID(want) {
			t.Fatalf("move onto %s = %+v, %v", want, move, err)
		}
	}
	if err := tree.Replace(webID("/doc"), generation("b")); err != nil {
		t.Fatal(err)
	}
	position, recovery, err := cursor.syncFocus(ctx, webID("/doc"))
	if err != nil {
		t.Fatal(err)
	}
	if position.Object.ID() != webID("/b2b") {
		t.Fatalf("recovery = %q onto %v, want recreated middle button /b2b", recovery, position.Object.ID())
	}
	move, err := cursor.MoveCaret(ctx, reader, CaretNextLine)
	if err != nil || !move.Moved || move.Position.Object.ID() != webID("/b3b") {
		t.Fatalf("move after recreation = %+v, %v; caret did not progress", move, err)
	}
}

func TestDocumentCaretMoveCrossesTextInvalidatedLines(t *testing.T) {
	ctx := context.Background()
	reader := caretTextReader{
		webID("/first"): "Counter first 100", webID("/second"): "Counter second 200",
	}
	node := func(path, role string, children ...atspi.ObjectID) atspi.TreeNode {
		return atspi.TreeNode{Snapshot: atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role,
			CharacterCount: utf8.RuneCountInString(reader[webID(path)])}, Children: children}
	}
	tree, err := atspi.NewAccessibleTree(webID("/doc"), []atspi.TreeNode{
		node("/doc", "document web", webID("/paragraph")),
		node("/paragraph", "paragraph", webID("/first"), webID("/second")),
		node("/first", "static"), node("/second", "static"),
	})
	if err != nil {
		t.Fatal(err)
	}
	cursor, _ := NewDocumentCursor(tree)
	if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
		t.Fatal(err)
	}
	if move, err := cursor.MoveCaret(ctx, reader, CaretNextLine); err != nil || move.Text != "Counter first 100" {
		t.Fatalf("first line = %+v, %v", move, err)
	}
	tree.InvalidateText(webID("/first"))
	tree.InvalidateText(webID("/second"))
	if _, _, err := cursor.syncFocus(ctx, webID("/doc")); err != nil {
		t.Fatalf("sync across ticking text: %v", err)
	}
	move, err := cursor.MoveCaret(ctx, reader, CaretNextLine)
	if err != nil || !move.Moved || move.Text != "Counter second 200" {
		t.Fatalf("move across ticking text = %+v, %v", move, err)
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
	if !worker.recoverCapturedDocumentFocus(cursor, cursor.tree, &result, false) {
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
			position, recovery, err := cursor.syncFocus(ctx, webID("/doc"))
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

// Generic child-slot recovery needs positive evidence of recreation. A
// sole child has no sibling that retired (and a role-changed child is a
// different kind of object), so the place must fall back to the surviving
// container instead of transferring onto the unrelated replacement.
func TestDocumentCaretDoesNotRecoverUnrelatedChildByIndex(t *testing.T) {
	ctx := context.Background()
	reader := caretTextReader{}
	node := func(path, role, name string, children ...atspi.ObjectID) atspi.TreeNode {
		snapshot := atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role, Name: name}
		if role == "button" {
			snapshot.Focusable = true
		}
		return atspi.TreeNode{Snapshot: snapshot, Children: children}
	}
	for _, test := range []struct {
		name       string
		generation func(suffix string) []atspi.TreeNode
		landOn     string
		notOn      string
	}{
		{
			name: "sole child",
			generation: func(suffix string) []atspi.TreeNode {
				return []atspi.TreeNode{
					node("/doc", "document web", "", webID("/section")),
					node("/section", "section", "", webID("/only"+suffix)),
					node("/only"+suffix, "button", "Buy"),
				}
			},
			landOn: "/onlya", notOn: "/onlyb",
		},
		{
			name: "role change",
			generation: func(suffix string) []atspi.TreeNode {
				middle := node("/b2"+suffix, "button", "Buy two")
				if suffix == "b" {
					middle = node("/b2b", "check box", "Buy two")
				}
				return []atspi.TreeNode{
					node("/doc", "document web", "", webID("/section")),
					node("/section", "section", "", webID("/b1"+suffix), webID("/b2"+suffix), webID("/b3"+suffix)),
					node("/b1"+suffix, "button", "Buy one"), middle, node("/b3"+suffix, "button", "Buy three"),
				}
			},
			landOn: "/b2a", notOn: "/b2b",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree, err := atspi.NewAccessibleTree(webID("/doc"), test.generation("a"))
			if err != nil {
				t.Fatal(err)
			}
			cursor, _ := NewDocumentCursor(tree)
			if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
				t.Fatal(err)
			}
			for {
				move, err := cursor.MoveCaret(ctx, reader, CaretNextLine)
				if err != nil || !move.Moved {
					t.Fatalf("move onto %s = %+v, %v", test.landOn, move, err)
				}
				if move.Position.Object.ID() == webID(test.landOn) {
					break
				}
			}
			if err := tree.Replace(webID("/doc"), test.generation("b")); err != nil {
				t.Fatal(err)
			}
			position, recovery, err := cursor.syncFocus(ctx, webID("/doc"))
			if err != nil {
				t.Fatal(err)
			}
			if recovery == "replaced-child" || recovery == "replaced-child-index" || position.Object.ID() == webID(test.notOn) {
				t.Fatalf("recovery = %q onto %v; place transferred to unrelated child %s", recovery, position.Object.ID(), test.notOn)
			}
			if position.Object.ID() != webID("/section") {
				t.Fatalf("recovery = %q onto %v, want surviving container /section", recovery, position.Object.ID())
			}
		})
	}
}

// A chat client can re-render its whole latest turn: the article, its heading
// and its text all get new identities while the thread container survives.
// The rebuilt copy of the heading is the same reading position.
func TestDocumentCaretRecoversHeadingInRebuiltBranch(t *testing.T) {
	ctx := context.Background()
	generation := func(suffix, heading string) []atspi.TreeNode {
		node := func(path, role, name string, children ...string) atspi.TreeNode {
			snapshot := atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role, Name: name, CharacterCount: len(name)}
			result := atspi.TreeNode{Snapshot: snapshot}
			for _, child := range children {
				result.Children = append(result.Children, webID(child))
			}
			return result
		}
		return []atspi.TreeNode{
			node("/doc", "document web", "", "/thread"),
			node("/thread", "section", "", "/first", "/turn"+suffix),
			node("/first", "article", "", "/reply"),
			node("/reply", "static", "Earlier reply"),
			node("/turn"+suffix, "article", "", "/heading"+suffix, "/body"+suffix),
			node("/heading"+suffix, "heading", heading),
			node("/body"+suffix, "paragraph", "Latest answer"),
		}
	}
	for _, test := range []struct {
		name, heading, want, recovery string
	}{
		{"identical copy", "Assistant said:", "/headingb", "replicated-subtree"},
		// A changed copy is not the same position, but the earlier reply is
		// still a verified boundary: reading continues in the gap before the
		// rebuilt turn instead of restarting the thread.
		{"changed heading", "Assistant is typing", "/turnb", "removed-gap"},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree, err := atspi.NewAccessibleTree(webID("/doc"), generation("a", "Assistant said:"))
			if err != nil {
				t.Fatal(err)
			}
			cursor, _ := NewDocumentCursor(tree)
			if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
				t.Fatal(err)
			}
			if move, err := cursor.Move(ctx, DocumentHeading, 0, false); err != nil || move.Position.Object.ID() != webID("/headinga") {
				t.Fatalf("heading navigation: %+v, %v", move, err)
			}
			// Removal events arrive first: the trimmed thread is not settled,
			// so recovery waits for a capture instead of choosing a fallback.
			tree.Invalidate(webID("/turna"))
			if _, recovery, err := cursor.syncFocus(ctx, webID("/doc")); !errors.Is(err, atspi.ErrIncompleteTree) || recovery != "awaiting-capture" {
				t.Fatalf("unsettled survivor: recovery=%q err=%v", recovery, err)
			}
			if err := tree.Replace(webID("/doc"), generation("b", test.heading)); err != nil {
				t.Fatal(err)
			}
			position, recovery, err := cursor.syncFocus(ctx, webID("/doc"))
			if err != nil || recovery != test.recovery || position.Object.ID() != webID(test.want) {
				t.Fatalf("recovery = %q onto %v, %v; want %q onto %s", recovery, position.Object.ID(), err, test.recovery, test.want)
			}
		})
	}
}

// A feed can remove the post being read. Reading must continue from the gap
// it left: forward at the next surviving post, backward at the previous one,
// never restarting the feed or stepping one item too far.
func TestDocumentRecoveryContinuesFromRemovedItemGap(t *testing.T) {
	ctx := context.Background()
	reader := caretTextReader{webID("/start"): "Feed start", webID("/more"): "Load more"}
	for _, post := range []string{"a", "b", "c", "x"} {
		reader[webID("/title"+post)] = "Title " + post
		reader[webID("/body"+post)] = "Body " + post
		reader[webID("/titlenew"+post)] = "Title " + post
		reader[webID("/bodynew"+post)] = "Body " + post
	}
	node := func(path, role string, children ...string) atspi.TreeNode {
		result := atspi.TreeNode{Snapshot: atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role,
			Name: reader[webID(path)], CharacterCount: len(reader[webID(path)])}}
		for _, child := range children {
			result.Children = append(result.Children, webID(child))
		}
		result.Snapshot.SupportsClick = role == "push button"
		return result
	}
	// page builds the document with the given posts in order. A post named
	// "new" plus a letter is a rebuilt copy with new identities.
	page := func(posts ...string) []atspi.TreeNode {
		feed := make([]string, 0, len(posts))
		for _, post := range posts {
			feed = append(feed, "/post"+post)
		}
		nodes := []atspi.TreeNode{node("/doc", "document web", "/start", "/feed", "/more"), node("/start", "static"),
			node("/feed", "section", feed...), node("/more", "push button")}
		for _, post := range posts {
			nodes = append(nodes, node("/post"+post, "article", "/heading"+post, "/paragraph"+post),
				node("/heading"+post, "heading", "/title"+post), node("/title"+post, "static"),
				node("/paragraph"+post, "paragraph", "/body"+post), node("/body"+post, "static"))
		}
		return nodes
	}
	start := func(t *testing.T, landOn string) (*atspi.AccessibleTree, *DocumentCursor) {
		t.Helper()
		tree, err := atspi.NewAccessibleTree(webID("/doc"), page("a", "b", "c"))
		if err != nil {
			t.Fatal(err)
		}
		cursor, _ := NewDocumentCursor(tree)
		if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
			t.Fatal(err)
		}
		for range 10 {
			move, err := cursor.MoveCaret(ctx, reader, CaretNextLine)
			if err != nil || !move.Moved {
				t.Fatalf("reading toward %s: %+v, %v", landOn, move, err)
			}
			if move.Text == landOn {
				return tree, cursor
			}
		}
		t.Fatalf("never reached %q", landOn)
		return nil, nil
	}
	for _, test := range []struct {
		name, landOn string
		posts        []string
		recovery     string
		anchor       string
		down, up     string
		heading      string
		headingBack  string
	}{
		{name: "removed", landOn: "Body b", posts: []string{"a", "c"}, recovery: "removed-gap", anchor: "/postc",
			down: "Title c", up: "Body a", heading: "/headingc", headingBack: "/headinga"},
		{name: "removed first", landOn: "Body a", posts: []string{"b", "c"}, recovery: "removed-gap", anchor: "/postb",
			down: "Title b", up: "Feed start", heading: "/headingb", headingBack: "/headingc"},
		{name: "removed first with insertion", landOn: "Body a", posts: []string{"x", "b", "c"}, recovery: "removed-gap", anchor: "/postb",
			down: "Title x", up: "Body x", heading: "/headingx", headingBack: "/headingx"},
		{name: "removed last", landOn: "Body c", posts: []string{"a", "b"}, recovery: "removed-gap", anchor: "/more",
			down: "Load more", up: "Body b", heading: "/headinga", headingBack: "/headingb"},
		// New content in the gap is read in order from either side.
		{name: "replaced by another post", landOn: "Title b", posts: []string{"a", "x", "c"}, recovery: "removed-gap", anchor: "/postc",
			down: "Title x", up: "Body x", heading: "/headingx", headingBack: "/headingx"},
		// A rebuilt copy is still the same position when a post is inserted
		// above it: it is the only child between the same neighbors.
		{name: "rebuilt below an insertion", landOn: "Body b", posts: []string{"x", "a", "newb", "c"}, recovery: "replicated-subtree",
			anchor: "/bodynewb", down: "Title c", up: "Title b", heading: "/headingc", headingBack: "/headingnewb"},
		// Reordered neighbors prove nothing about where the gap is.
		{name: "removed then reordered", landOn: "Body b", posts: []string{"c", "a"}, recovery: "surviving-parent", anchor: "/feed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, check := range []string{"down", "up", "heading", "heading back"} {
				if test.down == "" && check != "down" {
					continue
				}
				tree, cursor := start(t, test.landOn)
				if err := tree.Replace(webID("/doc"), page(test.posts...)); err != nil {
					t.Fatal(err)
				}
				position, recovery, err := cursor.syncFocus(ctx, webID("/doc"))
				if err != nil || recovery != test.recovery || position.Object.ID() != webID(test.anchor) {
					t.Fatalf("recovery = %q onto %v, %v; want %q onto %s", recovery, position.Object.ID(), err, test.recovery, test.anchor)
				}
				if test.recovery == "removed-gap" {
					// Repeated focus synchronization (including an activation key)
					// must not turn the gap anchor into a selected control.
					if _, err := cursor.syncActionFocus(ctx, webID("/doc")); err == nil {
						t.Fatal("activation accepted a recovered gap")
					}
					if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
						t.Fatal(err)
					}
					if _, err := cursor.ActivationTarget(); err != ErrNoDocumentAction {
						t.Fatalf("gap action = %v, want %v", err, ErrNoDocumentAction)
					}
				}
				if test.down == "" {
					continue
				}
				switch check {
				case "down", "up":
					command, want := CaretNextLine, test.down
					if check == "up" {
						command, want = CaretPreviousLine, test.up
					}
					move, err := cursor.MoveCaret(ctx, reader, command)
					got := move.Text
					if move.Position.Snapshot.Role == "push button" {
						got = move.Position.Snapshot.Name
						if target, err := cursor.ActivationTarget(); err != nil || target.ID() != move.Position.Object.ID() {
							t.Fatalf("action on explicitly navigated button = %v, %v", target, err)
						}
					}
					if err != nil || !move.Moved || got != want {
						t.Fatalf("%s from the gap = %q moved=%v err=%v, want %q", check, got, move.Moved, err, want)
					}
				default:
					want := test.heading
					if check == "heading back" {
						want = test.headingBack
					}
					move, err := cursor.Move(ctx, DocumentHeading, 0, check == "heading back")
					if err != nil || !move.Moved || move.Position.Object.ID() != webID(want) {
						t.Fatalf("%s from the gap = %v moved=%v err=%v, want %s", check, move.Position.Object.ID(), move.Moved, err, want)
					}
				}
			}
		})
	}
}

func TestDocumentReplicaUnnamedTextRequiresDigest(t *testing.T) {
	ctx := context.Background()
	page := func(suffix, content string) []atspi.TreeNode {
		node := func(path, role string, children ...string) atspi.TreeNode {
			n := atspi.TreeNode{Snapshot: atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: role}}
			for _, child := range children {
				n.Children = append(n.Children, webID(child))
			}
			return n
		}
		leaf := node("/body"+suffix, "paragraph")
		leaf.Snapshot.CharacterCount = len(content)
		leaf.Snapshot.DocumentTextDigest = sha256.Sum256([]byte(content))
		return []atspi.TreeNode{node("/doc", "document web", "/before", "/post"+suffix, "/after"), node("/before", "paragraph"),
			node("/post"+suffix, "article", "/body"+suffix), leaf, node("/after", "paragraph")}
	}
	for _, test := range []struct{ content, recovery, target string }{
		{"Same text", "replicated-subtree", "/bodyb"},
		{"New words", "removed-gap", "/after"},
	} {
		t.Run(test.recovery, func(t *testing.T) {
			tree, err := atspi.NewAccessibleTree(webID("/doc"), page("a", "Same text"))
			if err != nil {
				t.Fatal(err)
			}
			cursor, _ := NewDocumentCursor(tree)
			if _, err := cursor.SyncFocus(ctx, webID("/doc")); err != nil {
				t.Fatal(err)
			}
			reader := caretTextReader{webID("/bodya"): "Same text"}
			if move, err := cursor.MoveCaret(ctx, reader, CaretNextLine); err != nil || !move.Moved || move.Text != "Same text" {
				t.Fatalf("initial read = %+v, %v", move, err)
			}
			if err := tree.Replace(webID("/doc"), page("b", test.content)); err != nil {
				t.Fatal(err)
			}
			position, recovery, err := cursor.syncFocus(ctx, webID("/doc"))
			if err != nil || recovery != test.recovery || position.Object.ID() != webID(test.target) {
				t.Fatalf("recovery = %q, %v, %v; want %q at %s", recovery, position.Object.ID(), err, test.recovery, test.target)
			}
		})
	}
}
