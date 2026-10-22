// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

func TestFlatReviewRetainsHealthyContentAndReportsOmissions(t *testing.T) {
	for _, issue := range []atspi.VisibleText{
		{Limited: true, Issue: atspi.TextCharacterLimit},
		{Issue: atspi.TextProviderFailure},
	} {
		bad := flatNode("/bad", "", 0, 30)
		bad.Snapshot.Name = "Unavailable object name must not replace its text"
		bad.Text = issue
		good := flatNode("/good", "Readable content", 0, 0)
		cursor := &FlatCursor{}
		if err := cursor.Refresh(context.Background(), flatTree(t, good, bad), objectID("/good")); err != nil {
			t.Fatal(err)
		}
		position, _, err := cursor.Read(Line, 0)
		if err != nil || position.Text != "Readable content" || cursor.completeness.OmittedObjects != 1 {
			t.Fatalf("partial review = %+v, %+v, %v", position, cursor.completeness, err)
		}
		if _, moved, err := cursor.Read(Line, 1); err != nil || moved {
			t.Fatalf("omitted object's name became content: moved=%v err=%v", moved, err)
		}
	}
}

func TestFlatReviewReportsUnavailableChildrenWithoutDroppingParentText(t *testing.T) {
	parent := flatNode("/parent", "Parent text", 0, 0)
	parent.ChildrenUnavailable = true
	cursor := &FlatCursor{}
	if err := cursor.Refresh(context.Background(), flatTree(t, parent), parent.Snapshot.ID()); err != nil {
		t.Fatal(err)
	}
	position, _, err := cursor.Read(Line, 0)
	if err != nil || position.Text != "Parent text" || cursor.completeness.UnavailableSubtrees != 1 {
		t.Fatalf("partial subtree = %+v, %+v, %v", position, cursor.completeness, err)
	}
}

func TestFlatReviewReportsUnavailableChildrenWithoutComponentBounds(t *testing.T) {
	parent := node("/parent", "")
	parent.Geometry = atspi.Geometry{VisibilityKnown: true, Visible: true, Showing: true}
	parent.ChildrenUnavailable = true
	good := flatNode("/good", "Readable", 0, 0)
	cursor := &FlatCursor{}
	if err := cursor.Refresh(context.Background(), flatTree(t, parent, good), good.Snapshot.ID()); err != nil {
		t.Fatal(err)
	}
	if cursor.completeness.UnavailableSubtrees != 1 {
		t.Fatalf("missing component bounds hid a failed subtree: %+v", cursor.completeness)
	}
}

func TestFlatReviewAnchorsPrunedFocusAtDisplayedParent(t *testing.T) {
	before := flatNode("/before", "Unrelated first line", 0, 0)
	parent := flatNode("/parent", "Focused parent text", 0, 30)
	leaf := node("/leaf", "")
	parent.Children = []atspi.ObjectID{leaf.Snapshot.ID()}
	root := flatNode("/window", "", 0, 0)
	root.Text = atspi.VisibleText{}
	root.Geometry.Bounds.Height = 100
	root.Snapshot.Role = "frame"
	root.Children = []atspi.ObjectID{before.Snapshot.ID(), parent.Snapshot.ID()}
	tree, err := atspi.NewAccessibleTree(root.Snapshot.ID(), []atspi.TreeNode{root, before, parent, leaf})
	if err != nil {
		t.Fatal(err)
	}
	cursor := &FlatCursor{}
	if err := cursor.Refresh(context.Background(), tree, leaf.Snapshot.ID()); err != nil {
		t.Fatal(err)
	}
	position, _, err := cursor.Read(Line, 0)
	if err != nil || position.Object != parent.Snapshot.ID() || position.Text != "Focused parent text" {
		t.Fatalf("pruned focus anchor = %+v, %v", position, err)
	}
}

func TestFlatWorkerWarnsOnceAndClearsRecoveredCompleteness(t *testing.T) {
	capturer := &fakeCapturer{calls: make(chan captureCall, 1)}
	worker, cancel := startWorker(t, capturer, time.Second)
	defer cancel()
	defer worker.Stop(context.Background())
	good := flatNode("/good", "Readable", 0, 0)
	bad := flatNode("/bad", "Unavailable", 0, 30)
	bad.Text = atspi.VisibleText{Limited: true}
	tree := flatTree(t, good, bad)
	worker.SyncFocus(good.Snapshot.ID())
	worker.ReadFlat(Line, 0)
	call := <-capturer.calls
	call.result <- captureResult{tree: tree}
	for index := 0; index < 2; index++ {
		if index != 0 {
			worker.ReadFlat(Character, 0)
		}
		result := waitResult(t, worker)
		if result.Err != nil || !result.FlatCompleteness.Incomplete() || result.FlatWarning != (index == 0) {
			t.Fatalf("partial result %d: %+v", index, result)
		}
	}
	bad = flatNode("/bad", "Recovered", 0, 30)
	fresh := flatTree(t, good, bad)
	snapshot, err := fresh.ReviewWindow(context.Background(), good.Snapshot.ID())
	if err != nil {
		t.Fatal(err)
	}
	if err := tree.Replace(objectID("/window"), snapshot.Nodes); err != nil {
		t.Fatal(err)
	}
	worker.ReadFlat(Line, 1)
	result := waitResult(t, worker)
	if result.Err != nil || result.FlatCompleteness.Incomplete() || result.FlatWarning || result.FlatPosition.Text != "Recovered" {
		t.Fatalf("recovery result = %+v", result)
	}
}
