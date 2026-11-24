// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

func roleNode(path, name, role string, children ...string) atspi.TreeNode {
	snapshot := atspi.NewSnapshot(path, name, role, "", "")
	snapshot.BusName = ":1.42"
	ids := make([]atspi.ObjectID, len(children))
	for i, child := range children {
		ids[i] = objectID(child)
	}
	return atspi.TreeNode{Snapshot: snapshot, Children: ids}
}

// application
//
//	frame "Window"
//	  section (unnamed)
//	    link "One"
//	    paragraph "Two"
//	      link "Inner"
//	  panel (unnamed)
//	    push button "Three"
//	frame "Other"
//	  push button "Elsewhere"
func itemTree(t *testing.T) *atspi.AccessibleTree {
	t.Helper()
	tree, err := atspi.NewAccessibleTree(objectID("/app"), []atspi.TreeNode{
		roleNode("/app", "Browser", "application", "/window", "/other"),
		roleNode("/window", "Window", "frame", "/section", "/panel"),
		roleNode("/section", "", "section", "/one", "/two"),
		roleNode("/one", "One", "link"),
		roleNode("/two", "Two", "paragraph", "/inner"),
		roleNode("/inner", "Inner", "link"),
		roleNode("/panel", "", "panel", "/three"),
		roleNode("/three", "Three", "push button"),
		roleNode("/other", "Other", "frame", "/elsewhere"),
		roleNode("/elsewhere", "Elsewhere", "push button"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func walk(t *testing.T, cursor *Cursor, direction Direction) []string {
	t.Helper()
	var names []string
	for range 20 {
		position, moved, err := cursor.Move(direction)
		if err != nil {
			t.Fatal(err)
		}
		if !moved {
			return names
		}
		names = append(names, position.Current.Name)
	}
	t.Fatal("item navigation did not stop at the window edge")
	return nil
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestBehaviorNextItemReadsTheWindowInOrderAndStopsAtItsEnd(t *testing.T) {
	cursor, err := NewCursor(itemTree(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cursor.SyncFocus(objectID("/one")); err != nil {
		t.Fatal(err)
	}
	if got, want := walk(t, cursor, NextItem), []string{"Two", "Inner", "Three"}; !equal(got, want) {
		t.Fatalf("next items = %v, want %v", got, want)
	}
	position, _ := cursor.Current()
	if position.Current.Name != "Three" {
		t.Fatalf("a failed move must stay on the last item, got %q", position.Current.Name)
	}
}

func TestBehaviorPreviousItemWalksBackToTheWindow(t *testing.T) {
	cursor, err := NewCursor(itemTree(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cursor.SyncFocus(objectID("/three")); err != nil {
		t.Fatal(err)
	}
	if got, want := walk(t, cursor, PreviousItem), []string{"Inner", "Two", "One", "Window"}; !equal(got, want) {
		t.Fatalf("previous items = %v, want %v", got, want)
	}
}

func TestBehaviorSetMovesReviewWithoutFocus(t *testing.T) {
	cursor, err := NewCursor(itemTree(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cursor.SyncFocus(objectID("/one")); err != nil {
		t.Fatal(err)
	}
	if err := cursor.Set(objectID("/inner")); err != nil {
		t.Fatal(err)
	}
	position, moved, err := cursor.Move(NextItem)
	if err != nil || !moved || position.Current.Name != "Three" {
		t.Fatalf("next item after set = %q, moved %v, error %v", position.Current.Name, moved, err)
	}
	// The same focus again must not pull review back from the touched object.
	if position, err := cursor.SyncFocus(objectID("/one")); err != nil || position.Current.Name != "Three" {
		t.Fatalf("unchanged focus moved review to %q, error %v", position.Current.Name, err)
	}
	if err := cursor.Set(objectID("/missing")); err == nil {
		t.Fatal("setting an object outside the tree must fail")
	}
}

func TestBehaviorItemSkipsOnlyUnnamedContainers(t *testing.T) {
	for _, tc := range []struct {
		role, name string
		skip       bool
	}{
		{"section", "", true}, {"panel", " ", true}, {"landmark", "", true}, {"tool bar", "", true},
		{"tool bar", "Bookmarks", false}, {"landmark", "Main", false},
		{"link", "", false}, {"push button", "", false}, {"entry", "", false},
	} {
		if got := ItemSkips(atspi.Snapshot{Role: tc.role, Name: tc.name}); got != tc.skip {
			t.Errorf("role %q name %q: skip=%v, want %v", tc.role, tc.name, got, tc.skip)
		}
	}
}

// A touch user may never produce a focus event. Touching an object must still
// give item navigation a starting point.
func TestBehaviorReviewObjectWorksWithoutAnyFocus(t *testing.T) {
	capturer := &fakeCapturer{calls: make(chan captureCall, 1)}
	worker, cancel := startWorker(t, capturer, time.Second)
	defer cancel()
	tree := itemTree(t)
	if err := worker.ReviewObject(objectID("/one")); err != nil {
		t.Fatal(err)
	}
	call := <-capturer.calls
	call.result <- captureResult{tree: tree}
	if err := worker.Move(NextItem); err != nil {
		t.Fatal(err)
	}
	result := waitResult(t, worker)
	if result.Err != nil || !result.Moved || result.Position.Current.Name != "Two" {
		t.Fatalf("next item without focus = %q, moved %v, error %v", result.Position.Current.Name, result.Moved, result.Err)
	}
}
