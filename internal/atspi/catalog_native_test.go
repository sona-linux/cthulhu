// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestNativeBrowserCatalogCapture(t *testing.T) {
	adapter, ctx, focus := startNativeCatalog(t)
	started := time.Now()
	// Match the reader's capture budget. Machine-dependent timings belong in
	// the native benchmark; correctness still requires the entire document.
	captureContext, captureCancel := context.WithTimeout(ctx, 15*time.Second)
	tree, err := adapter.CaptureDocument(captureContext, focus)
	captureCancel()
	elapsed := time.Since(started)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := tree.Root()
	document, err := tree.Document(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("cold catalog capture: %v, %d nodes", elapsed, len(document.Nodes))
	if len(document.Nodes) < 4800 {
		t.Fatalf("catalog capture lost nodes: %d", len(document.Nodes))
	}
	lastHeading := findNamedReference(t, tree, "Movie 599")
	line, err := adapter.ReadDocumentCaret(ctx, lastHeading, 0, DocumentCaretBrailleLine)
	if err != nil || strings.TrimSpace(line.Text) != "Movie 599" {
		t.Fatalf("last catalog heading text = %+v, %v", line, err)
	}
	geometry, err := adapter.CaptureDocumentSoundGeometry(ctx, findNamedReference(t, tree, "Choose language"), ObjectReference{})
	if err != nil || !geometry[0].ObjectKnown || !geometry[0].ReferenceKnown {
		t.Fatalf("catalog control sound geometry = %+v, %v", geometry[0], err)
	}
	// Dirty semantics/children must refresh even though cold nodes reuse the
	// native event cache. Removed objects must not survive the refresh.
	if out, err := exec.CommandContext(ctx, "xdotool", "key", "F9").CombinedOutput(); err != nil {
		t.Fatalf("update catalog: %v %s", err, out)
	}
	for {
		select {
		case event := <-adapter.Events():
			if event.Type != AccessibleNameEvent || event.Source.Name != "Catalog updated" {
				continue
			}
			captureContext, captureCancel = context.WithTimeout(ctx, 15*time.Second)
			tree, err = adapter.CaptureDocument(captureContext, focus)
			captureCancel()
			if err != nil {
				t.Fatal(err)
			}
			findNamedReference(t, tree, "Updated movie")
			findNamedReference(t, tree, "New movie")
			if _, err := tree.Resolve(lastHeading); err == nil {
				t.Fatal("removed catalog heading remained live")
			}
			return
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func startNativeCatalog(t testing.TB) (*Adapter, context.Context, ObjectID) {
	t.Helper()
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" {
		t.Skip("requires private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	adapter := New()
	adapter.SetCaptureSoundGeometry(true)
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adapter.Stop(context.Background()) })
	// Move away from the autofocus control and back to obtain a fresh event.
	if out, err := exec.CommandContext(ctx, "xdotool", "key", "--clearmodifiers", "Tab", "shift+Tab").CombinedOutput(); err != nil {
		t.Fatalf("focus catalog: %v %s", err, out)
	}
	var focus ObjectID
	for !focus.Valid() {
		select {
		case event := <-adapter.Events():
			if event.Type == FocusedStateEvent && event.Detail1 == 1 && event.Source.Name == "Choose language" {
				focus = event.Source.ID()
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	return adapter, ctx, focus
}

// Use a fresh browser/process and -benchtime=1x for each cold-cache sample.
// Further iterations retain libatspi's cache and measure warm native capture.
func BenchmarkNativeBrowserCatalogCapture(b *testing.B) {
	adapter, ctx, focus := startNativeCatalog(b)
	benchmarkCatalog(ctx, b, adapter, focus, 4800, "Movie 599")
}

// A page opened while the reader runs is not in the cache libatspi fills when
// it first meets the browser, so every object has to be asked for.
func BenchmarkNativeBrowserLateCatalogCapture(b *testing.B) {
	adapter, ctx, focus := startLateNativeCatalog(b)
	benchmarkCatalog(ctx, b, adapter, focus, 14400, "Movie 1799")
}

// startLateNativeCatalog replaces the catalog with a larger one and returns
// its focus once the page is quiet.
func startLateNativeCatalog(t testing.TB) (*Adapter, context.Context, ObjectID) {
	t.Helper()
	adapter, ctx, old := startNativeCatalog(t)
	if _, err := adapter.CaptureDocument(ctx, old); err != nil {
		t.Fatal(err)
	}
	pressNativeKey(ctx, t, "F8")
	focus := old
	quiet := time.NewTimer(20 * time.Second)
	for waiting := true; waiting; {
		select {
		case event := <-adapter.Events():
			if event.Type == FocusedStateEvent && event.Detail1 == 1 && event.Source.Name == "Choose language" && event.Source.ID() != old {
				focus = event.Source.ID()
			}
			if focus != old {
				quiet.Reset(1500 * time.Millisecond)
			}
		case <-quiet.C:
			waiting = false
		}
	}
	if focus == old {
		t.Fatal("large page never took focus")
	}
	return adapter, ctx, focus
}

func benchmarkCatalog(ctx context.Context, b *testing.B, adapter *Adapter, focus ObjectID, minimum int, lastHeading string) {
	b.Helper()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		// Retain native handles on their GLib owner, but require a full Go
		// capture instead of incremental reuse of the previous document.
		adapter.treeMutex.Lock()
		adapter.documentTree = nil
		adapter.treeMutex.Unlock()
		tree, err := adapter.CaptureDocument(ctx, focus)
		if err != nil {
			b.Fatal(err)
		}
		root, err := tree.Root()
		if err != nil {
			b.Fatal(err)
		}
		document, err := tree.Document(ctx, root)
		if err != nil || len(document.Nodes) < minimum {
			b.Fatalf("catalog capture: %d nodes, %v", len(document.Nodes), err)
		}
		found := false
		for _, node := range document.Nodes {
			if node.Snapshot.Name == lastHeading && node.Snapshot.Role == "heading" {
				found = true
			}
		}
		if !found {
			b.Fatal("last catalog heading missing")
		}
	}
}
