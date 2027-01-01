// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

func windowTextTree(t *testing.T, statusRole, container string) *atspi.AccessibleTree {
	t.Helper()
	first, second, button := flatNode("/first", "First line", 0, 0), flatNode("/second", "Second line", 0, 30), flatNode("/button", "Save", 250, 0)
	page := flatNode("/page", "", 0, 100)
	page.Text, page.Snapshot.Role = atspi.VisibleText{}, container
	page.Geometry.Bounds.Width = 1000
	page.Children = []atspi.ObjectID{objectID("/status")}
	status := flatNode("/status", "", 0, 100)
	status.Text, status.Snapshot.Role = atspi.VisibleText{}, statusRole
	status.Geometry.Bounds.Width = 1000
	status.Children = []atspi.ObjectID{objectID("/position"), objectID("/mode")}
	position, mode := flatNode("/position", "Line 4", 0, 100), flatNode("/mode", "Insert ", 250, 100)
	root := node("/window", "Example Window")
	root.Snapshot.Role = "frame"
	root.Geometry = atspi.Geometry{Bounds: atspi.Rectangle{Width: 2000, Height: 2000}, BoundsKnown: true, VisibilityKnown: true, Visible: true, Showing: true}
	root.Children = []atspi.ObjectID{objectID("/first"), objectID("/button"), objectID("/second"), objectID("/page")}
	tree, err := atspi.NewAccessibleTree(objectID("/window"), []atspi.TreeNode{root, first, button, second, page, status, position, mode})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func TestWindowAndStatusBarTextLeaveReviewInPlace(t *testing.T) {
	capturer := &fakeCapturer{calls: make(chan captureCall, 4)}
	worker, cancel := startWorker(t, capturer, time.Second)
	defer cancel()
	defer worker.Stop(context.Background())
	worker.SyncFocus(objectID("/second"))
	go func() { (<-capturer.calls).result <- captureResult{tree: windowTextTree(t, "status bar", "panel")} }()
	text, err := worker.ReadWindow(t.Context())
	if err != nil || text.Title != "Example Window" || !slices.Equal(text.Lines, []string{"First line Save", "Second line", "Line 4 Insert"}) {
		t.Fatalf("window = %q %q, %v", text.Title, text.Lines, err)
	}
	if len(text.SourceContexts) != 5 || len(text.SourceContexts[0]) == 0 {
		t.Fatalf("missing privacy sources: %d", len(text.SourceContexts))
	}
	status, err := worker.ReadStatusBar(t.Context())
	if err != nil || !slices.Equal(status.Lines, []string{"Line 4 Insert"}) {
		t.Fatalf("status bar = %q, %v", status.Lines, err)
	}
	if interest, err := worker.ObjectOfInterest(t.Context()); err != nil || interest.HasZone || interest.Object != objectID("/second") {
		t.Fatalf("reading changed the object of interest: %+v, %v", interest, err)
	}
	if err := worker.ReadFlat(Line, 0); err != nil {
		t.Fatal(err)
	}
	if result := waitResult(t, worker); result.Err != nil || result.FlatPosition.Text != "Second line" {
		t.Fatalf("flat review moved: %+v", result.FlatPosition)
	}
}

func TestStatusBarIgnoresOtherObjectsAndPageStatusRegions(t *testing.T) {
	for _, test := range []struct{ role, container string }{{"panel", "panel"}, {"status bar", "document web"}} {
		cursor := &FlatCursor{}
		if err := cursor.Refresh(t.Context(), windowTextTree(t, test.role, test.container), objectID("/second")); err != nil {
			t.Fatal(err)
		}
		if text, err := cursor.windowText(true); !errors.Is(err, ErrNoStatusBar) {
			t.Fatalf("%+v: status bar = %q, %v", test, text.Lines, err)
		}
	}
}

func TestWindowTextHonorsCancellation(t *testing.T) {
	worker, err := NewWorker(&fakeCapturer{}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := worker.ReadWindow(t.Context()); !errors.Is(err, ErrNoCurrent) {
		t.Fatalf("stopped worker = %v", err)
	}
	capturer := &fakeCapturer{calls: make(chan captureCall, 1)}
	running, cancel := startWorker(t, capturer, time.Minute)
	defer cancel()
	defer running.Stop(context.Background())
	running.SyncFocus(objectID("/first"))
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { _, err := running.ReadWindow(ctx); done <- err }()
	<-capturer.calls
	stop()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read = %v", err)
	}
	// The abandoned capture must not hold the worker.
	next, cancelNext := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelNext()
	if _, err := running.ObjectOfInterest(next); err != nil {
		t.Fatalf("worker stayed busy: %v", err)
	}
}
