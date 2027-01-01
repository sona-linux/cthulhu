// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func pressNativeKey(ctx context.Context, t testing.TB, keys ...string) {
	t.Helper()
	if out, err := exec.CommandContext(ctx, "xdotool", append([]string{"key", "--clearmodifiers"}, keys...)...).CombinedOutput(); err != nil {
		t.Fatalf("press %v: %v %s", keys, err, out)
	}
}

// focusNativePage tabs into the page and waits for its events to settle.
func focusNativePage(ctx context.Context, t testing.TB, adapter *Adapter) ObjectID {
	t.Helper()
	var focus ObjectID
	for range 40 {
		pressNativeKey(ctx, t, "Tab")
		quiet := time.NewTimer(400 * time.Millisecond)
		for waiting := true; waiting; {
			select {
			case event := <-adapter.Events():
				if event.Type == FocusedStateEvent && event.Detail1 == 1 {
					focus = event.Source.ID()
				}
			case <-quiet.C:
				waiting = false
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		if focus.Valid() {
			if _, err := adapter.CaptureDocumentContext(ctx, focus); err == nil {
				return focus
			}
		}
	}
	t.Fatal("page never took focus")
	return ObjectID{}
}

// describeNativePage lists a captured page without its object identities,
// which a reload replaces.
func describeNativePage(ctx context.Context, t testing.TB, adapter *Adapter) []string {
	t.Helper()
	tree, err := adapter.CaptureDocument(ctx, focusNativePage(ctx, t, adapter))
	if err != nil {
		t.Fatal(err)
	}
	root, err := tree.Root()
	if err != nil {
		t.Fatal(err)
	}
	document, err := tree.Document(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	places := make(map[ObjectID]int, len(document.Nodes))
	for index, node := range document.Nodes {
		places[node.Snapshot.ID()] = index
	}
	lines := make([]string, len(document.Nodes))
	for index, node := range document.Nodes {
		children := make([]int, len(node.Children))
		for position, child := range node.Children {
			children[position] = places[child]
		}
		links := make([]string, len(node.Snapshot.TextChildren))
		for position, child := range node.Snapshot.TextChildren {
			links[position] = fmt.Sprintf("%d:%d", child.Offset, places[child.Child])
		}
		snapshot := node.Snapshot
		if snapshot.TablePath != "" {
			snapshot.TablePath = fmt.Sprint(places[NewObjectID(snapshot.BusName, snapshot.TablePath)])
		}
		snapshot.BusName, snapshot.Path, snapshot.TextChildren, snapshot.Focused = "", "", nil, false
		lines[index] = fmt.Sprintf("%d children=%v links=%v hidden=%v %+v", index, children, links, node.Hidden, snapshot)
	}
	return lines
}

func startNativePage(t testing.TB) (*Adapter, context.Context) {
	t.Helper()
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" {
		t.Skip("requires private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	t.Cleanup(cancel)
	adapter := New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adapter.Stop(context.Background()) })
	return adapter, ctx
}

// Objects read in batches must equal the same page read one request at a time.
func TestNativeBrowserBatchedCapture(t *testing.T) {
	adapter, ctx := startNativePage(t)
	adapter.singleReads = true
	single := describeNativePage(ctx, t, adapter)
	// A reload gives every object a new identity, so nothing is cached.
	pressNativeKey(ctx, t, "F5")
	time.Sleep(time.Second)
	adapter.singleReads = false
	batched := describeNativePage(ctx, t, adapter)
	t.Logf("%d objects", len(single))
	links := 0
	for index := range min(len(single), len(batched)) {
		if single[index] != batched[index] {
			t.Errorf("object differs\n single %s\nbatched %s", single[index], batched[index])
		}
		if !strings.Contains(single[index], "links=[]") {
			links++
		}
	}
	if len(single) != len(batched) {
		t.Errorf("single reading found %d objects, batched %d", len(single), len(batched))
	}
	if links == 0 {
		t.Error("the page has no embedded children to compare")
	}
}

// Focus has to be reported while a large page is still being read, and a page
// which changes during that time must not leave old content in the tree. Only a
// page opened after the reader started shows whether events wait: reading an
// already cached page makes single requests which let them through anyway.
func TestNativeBrowserCaptureYieldsToEvents(t *testing.T) {
	adapter, ctx, focus := startLateNativeCatalog(t)
	type capture struct {
		tree *AccessibleTree
		err  error
	}
	finished := make(chan capture, 1)
	started := time.Now()
	go func() {
		tree, err := adapter.CaptureDocument(ctx, focus)
		finished <- capture{tree, err}
	}()
	// Well inside the read, past the queries which start it.
	time.Sleep(150 * time.Millisecond)
	pressed := time.Now()
	pressNativeKey(ctx, t, "Tab")
	for focused := false; !focused; {
		select {
		case event := <-adapter.Events():
			focused = event.Type == FocusedStateEvent && event.Detail1 == 1 && event.Source.Name == "Watch movie 0"
		case result := <-finished:
			t.Fatalf("focus waited for the whole page: %v", result.err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	focusDelay := time.Since(pressed)
	pressNativeKey(ctx, t, "F9")
	changed := false
	var result capture
	for result.tree == nil || !changed {
		select {
		case event := <-adapter.Events():
			changed = changed || event.Type == AccessibleNameEvent && event.Source.Name == "Catalog updated"
		case result = <-finished:
			if result.err != nil {
				t.Fatal(result.err)
			}
			elapsed := time.Since(started)
			t.Logf("focus after %v of a %v capture; page changed before its end: %t", focusDelay, elapsed, changed)
			// Arriving just before the end means that events waited for the
			// reading and only came through with the walk which follows it.
			if remaining := elapsed - pressed.Sub(started); focusDelay > remaining/2 {
				t.Errorf("focus took %v with %v of the capture left", focusDelay, remaining)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tree, err := adapter.CaptureDocument(ctx, focus)
	if err != nil {
		t.Fatal(err)
	}
	findNamedReference(t, tree, "Updated movie")
	findNamedReference(t, tree, "New movie")
	findNamedReference(t, tree, "Catalog updated")
	root, _ := tree.Root()
	document, err := tree.Document(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range document.Nodes {
		if node.Snapshot.Name == "Movie 0" || node.Snapshot.Name == "Movie 1799" {
			t.Errorf("%s is no longer on the page", node.Snapshot.Name)
		}
	}
}

// A command given up halfway through a page must not disturb the next one, and
// the reader has to be able to stop while one is unfinished.
func TestNativeBrowserInterruptedCapture(t *testing.T) {
	adapter, ctx, focus := startNativeCatalog(t)
	for _, budget := range []time.Duration{20 * time.Millisecond, 120 * time.Millisecond} {
		short, cancel := context.WithTimeout(ctx, budget)
		_, err := adapter.CaptureDocument(short, focus)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("capture abandoned after %v returned %v", budget, err)
		}
		// A timeout normally leaves the provider alone for a while.
		adapter.hungMutex.Lock()
		adapter.hungBuses = nil
		adapter.hungMutex.Unlock()
	}
	tree, err := adapter.CaptureDocument(ctx, focus)
	if err != nil {
		t.Fatal(err)
	}
	findNamedReference(t, tree, "Movie 599")

	pressNativeKey(ctx, t, "F5")
	time.Sleep(time.Second)
	focus = focusNativePage(ctx, t, adapter)
	abandoned, abandon := context.WithCancel(ctx)
	finished := make(chan error, 1)
	go func() {
		_, err := adapter.CaptureDocument(abandoned, focus)
		finished <- err
	}()
	time.Sleep(120 * time.Millisecond)
	// The unfinished read is still held when the reader stops.
	abandon()
	stopped, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := adapter.Stop(stopped); err != nil {
		t.Fatalf("stop after an abandoned read: %v", err)
	}
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("abandoned capture returned %v", err)
		}
	case <-stopped.Done():
		t.Fatal("capture never returned after the reader stopped")
	}
}
