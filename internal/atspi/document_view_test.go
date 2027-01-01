// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestNavigationDocumentConcurrentReplacementKeepsViewsImmutable(t *testing.T) {
	tree, _ := NewAccessibleTree(testID("/root"), documentTestNodes())
	ref, _ := tree.Reference(testID("/heading"))
	var workers sync.WaitGroup
	workers.Add(1)
	go func() {
		defer workers.Done()
		for range 100 {
			nodes := documentTestNodes()
			for index := range nodes {
				nodes[index].Snapshot.Name = "Replacement"
			}
			if err := tree.Replace(testID("/root"), nodes); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	defer workers.Wait()
	for range 100 {
		view, err := tree.NavigationDocument(context.Background(), ref)
		if err != nil {
			t.Fatal(err)
		}
		replaced := view.Context.Ancestors[0].Name == "Replacement"
		for _, node := range view.Nodes {
			if (node.Snapshot.Name == "Replacement") != replaced {
				t.Fatal("mixed replacement data in shared view")
			}
		}
		if err := tree.ValidateDocumentRange(context.Background(), view, 0, len(view.Nodes)-1); err != nil && !errors.Is(err, ErrStaleObject) {
			t.Fatal(err)
		}
	}
}

func TestNavigationDocumentSharesOnlyImmutableData(t *testing.T) {
	tree, _ := NewAccessibleTree(testID("/root"), documentTestNodes())
	ref, _ := tree.Reference(testID("/heading"))
	first, err := tree.NavigationDocument(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	second, err := tree.NavigationDocument(context.Background(), ref)
	if err != nil || !first.SameContent(second) || &first.Nodes[0] != &second.Nodes[0] {
		t.Fatal("unchanged document data was rebuilt", err)
	}
	copy, err := tree.Document(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	copy.Nodes[0].Snapshot.Name = "Changed copy"
	if first.Nodes[0].Snapshot.Name == "Changed copy" {
		t.Fatal("owned snapshot modified shared navigation data")
	}
	for index, node := range first.Nodes {
		if got, ok := first.Index(node.Reference.ID()); !ok || got != index {
			t.Fatalf("index for %v = %d, %v", node.Reference.ID(), got, ok)
		}
		if end := first.SubtreeEnd(index); end < index || end >= len(first.Nodes) {
			t.Fatalf("invalid subtree end %d", end)
		}
	}
}

func TestNavigationDocumentValidatesOnlyTraversedBranches(t *testing.T) {
	for _, test := range []struct {
		name       string
		invalidate func(*AccessibleTree)
		want       error
	}{
		{"text", func(tree *AccessibleTree) { tree.InvalidateText(testID("/link")) }, ErrStaleText},
		{"semantics", func(tree *AccessibleTree) { tree.InvalidateSnapshot(testID("/link")) }, ErrStaleSnapshot},
		{"geometry", func(tree *AccessibleTree) { tree.InvalidateGeometry(testID("/inner")) }, ErrStaleGeometry},
		{"children", func(tree *AccessibleTree) { tree.MarkChildrenChanged(testID("/inner")) }, ErrIncompleteTree},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree, _ := NewAccessibleTree(testID("/root"), documentTestNodes())
			ref, _ := tree.Reference(testID("/heading"))
			view, err := tree.NavigationDocument(context.Background(), ref)
			if err != nil {
				t.Fatal(err)
			}
			test.invalidate(tree)
			current, err := tree.NavigationDocument(context.Background(), ref)
			if err != nil || !current.SameContent(view) {
				t.Fatal("unrelated dirty branch rebuilt document", err)
			}
			heading, _ := view.Index(ref.ID())
			if err := tree.ValidateDocumentRange(context.Background(), view, heading, heading); err != nil {
				t.Fatal("unrelated update blocked current heading", err)
			}
			if err := tree.ValidateDocumentRange(context.Background(), view, heading, len(view.Nodes)-1); !errors.Is(err, test.want) {
				t.Fatalf("traversed stale branch: %v, want %v", err, test.want)
			}
		})
	}
}

// Caret moves read text and line bounds live from the provider, so text,
// geometry, or child-order staleness along the traversed range must not
// force a recapture first: on ticking pages some counter between caret and
// target is always mid-update, and strict validation traps the caret no
// matter how often it recaptures. Identity and semantics stay strict, and
// the strict range validation used by structural navigation is unchanged.
func TestValidateDocumentCaretRangeToleratesTextAndGeometryStaleness(t *testing.T) {
	for _, test := range []struct {
		name       string
		invalidate func(*AccessibleTree)
		want       error
		wantStrict error
	}{
		{"text", func(tree *AccessibleTree) { tree.InvalidateText(testID("/link")) }, nil, ErrStaleText},
		{"geometry", func(tree *AccessibleTree) { tree.InvalidateGeometry(testID("/inner")) }, nil, ErrStaleGeometry},
		{"semantics", func(tree *AccessibleTree) { tree.InvalidateSnapshot(testID("/link")) }, ErrStaleSnapshot, ErrStaleSnapshot},
		// The move from the heading enters /inner, whose children are
		// unknown: new text there would be skipped without a recapture.
		{"children", func(tree *AccessibleTree) { tree.MarkChildrenChanged(testID("/inner")) }, ErrIncompleteTree, ErrIncompleteTree},
		// The containing document's child order matters only to strict moves.
		{"container children", func(tree *AccessibleTree) { tree.MarkChildrenChanged(testID("/doc")) }, nil, ErrIncompleteTree},
		{"endpoint children", func(tree *AccessibleTree) { tree.MarkChildrenChanged(testID("/heading")) }, nil, ErrIncompleteTree},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree, _ := NewAccessibleTree(testID("/root"), documentTestNodes())
			ref, _ := tree.Reference(testID("/heading"))
			view, err := tree.NavigationDocument(context.Background(), ref)
			if err != nil {
				t.Fatal(err)
			}
			test.invalidate(tree)
			heading, _ := view.Index(ref.ID())
			if err := tree.ValidateDocumentCaretRange(context.Background(), view, heading, len(view.Nodes)-1); !errors.Is(err, test.want) {
				t.Fatalf("caret validation: %v, want %v", err, test.want)
			}
			if err := tree.ValidateDocumentRange(context.Background(), view, heading, len(view.Nodes)-1); !errors.Is(err, test.wantStrict) {
				t.Fatalf("strict validation changed: %v, want %v", err, test.wantStrict)
			}
			// The live fallback runs after a fresh capture already changed
			// again. It keeps identity and semantic checks only.
			wantLive := test.want
			if errors.Is(wantLive, ErrIncompleteTree) {
				wantLive = nil
			}
			if err := tree.ValidateDocumentCaretRangeLive(context.Background(), view, heading, len(view.Nodes)-1); !errors.Is(err, wantLive) {
				t.Fatalf("live caret validation: %v, want %v", err, wantLive)
			}
		})
	}
}

// A feed whose posts were all replaced keeps its own identity but has no
// children in a view rebuilt before the next capture. A caret move past it
// must recapture rather than skip every post.
func TestValidateDocumentCaretRangeRefusesToCrossUnknownChildren(t *testing.T) {
	node := func(path, role string, children ...ObjectID) TreeNode {
		n := testNode(path, path, children...)
		n.Snapshot.Role = role
		return n
	}
	tree, err := NewAccessibleTree(testID("/doc"), []TreeNode{
		node("/doc", "document web", testID("/start"), testID("/feed"), testID("/more")),
		node("/start", "heading"),
		node("/feed", "section", testID("/post")),
		node("/post", "article"),
		node("/more", "push button"),
	})
	if err != nil {
		t.Fatal(err)
	}
	tree.InvalidateChildren(testID("/feed"))
	start, _ := tree.Reference(testID("/start"))
	view, err := tree.NavigationDocument(context.Background(), start)
	if err != nil {
		t.Fatal(err)
	}
	from, _ := view.Index(testID("/start"))
	to, found := view.Index(testID("/more"))
	if !found || to != from+2 {
		t.Fatalf("rebuilt view should hold start, empty feed and button: %+v", view.Nodes)
	}
	if err := tree.ValidateDocumentCaretRange(context.Background(), view, from, to); !errors.Is(err, ErrIncompleteTree) {
		t.Fatalf("caret move over a feed with unknown children: %v, want %v", err, ErrIncompleteTree)
	}
	if err := tree.ValidateDocumentCaretRange(context.Background(), view, to, from); !errors.Is(err, ErrIncompleteTree) {
		t.Fatalf("backward caret move over a feed with unknown children: %v, want %v", err, ErrIncompleteTree)
	}
	if err := tree.ValidateDocumentCaretRangeLive(context.Background(), view, from, to); !errors.Is(err, ErrIncompleteTree) {
		t.Fatalf("live fallback over a feed with unknown children: %v, want %v", err, ErrIncompleteTree)
	}
	for _, validate := range []func(context.Context, DocumentSnapshot, int, int) error{tree.ValidateDocumentCaretRange, tree.ValidateDocumentCaretRangeLive} {
		if err := validate(context.Background(), view, from+1, to); !errors.Is(err, ErrIncompleteTree) {
			t.Fatalf("leaving a feed with an unknown child list: %v, want %v", err, ErrIncompleteTree)
		}
	}
	if err := tree.ValidateDocumentCaretRange(context.Background(), view, to, to); err != nil {
		t.Fatalf("staying on the button: %v", err)
	}
}

func TestNavigationDocumentRejectsRetiredViewsAndCanceledMoves(t *testing.T) {
	tree, _ := NewAccessibleTree(testID("/root"), documentTestNodes())
	ref, _ := tree.Reference(testID("/heading"))
	view, _ := tree.NavigationDocument(context.Background(), ref)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := tree.ValidateDocumentRange(ctx, view, 0, 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := tree.Replace(testID("/root"), documentTestNodes()); err != nil {
		t.Fatal(err)
	}
	if err := tree.ValidateDocumentRange(context.Background(), view, 0, 0); !errors.Is(err, ErrStaleObject) {
		t.Fatal("replacement retained old view", err)
	}
	fresh, _ := tree.NavigationDocument(context.Background(), ref)
	if fresh.SameContent(view) {
		t.Fatal("replacement reused navigation data")
	}
	tree.Invalidate(testID("/link"))
	if err := tree.ValidateDocumentRange(context.Background(), fresh, 0, 0); !errors.Is(err, ErrStaleObject) {
		t.Fatal("removal retained old topology", err)
	}
}

func TestNavigationDocumentValidatesDerivedRowDependencies(t *testing.T) {
	node := func(path, role string, children ...ObjectID) TreeNode {
		n := testNode(path, path, children...)
		n.Snapshot.Role = role
		return n
	}
	nodes := []TreeNode{node("/doc", "document web", testID("/table")), node("/table", "table", testID("/first"), testID("/second")), node("/first", "table cell", testID("/text")), node("/text", "static"), node("/second", "table cell")}
	for _, index := range []int{2, 4} {
		nodes[index].Snapshot.TablePositionKnown = true
		nodes[index].Snapshot.TableColumnIndex = index/2 - 1
	}
	tree, err := NewAccessibleTree(testID("/doc"), nodes)
	if err != nil {
		t.Fatal(err)
	}
	ref, _ := tree.Reference(testID("/text"))
	view, err := tree.NavigationDocument(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	index, _ := view.Index(ref.ID())
	tree.InvalidateText(testID("/second"))
	if err := tree.ValidateDocumentRange(context.Background(), view, index, index); !errors.Is(err, ErrStaleText) {
		t.Fatal("cached full row ignored a changed sibling cell", err)
	}
}
