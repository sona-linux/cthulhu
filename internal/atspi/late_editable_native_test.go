// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

// A paragraph captured before its container became contenteditable keeps a
// read-only state in the AT-SPI cache. Caret events in it must still report
// editable text, or the reader drops them as stray document caret movement
// (ChatGPT canvas: the first verse went silent while later ones spoke).
func TestNativeBrowserLateEditableCaret(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" {
		t.Skip("requires private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	adapter := New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer adapter.Stop(context.Background())
	tree, err := adapter.CaptureDesktop(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Resolving the paragraph caches its read-only state before the editor opens.
	paragraph := findRoleReference(t, tree, "paragraph")
	if snapshot, err := tree.Resolve(paragraph); err != nil || snapshot.Editable {
		t.Fatalf("fixture paragraph before opening: %+v, %v", snapshot, err)
	}
	if out, err := exec.CommandContext(ctx, "xdotool", "key", "--clearmodifiers", "Return").CombinedOutput(); err != nil {
		t.Fatalf("open editor: %v %s", err, out)
	}
	moved := false
	for {
		select {
		case event := <-adapter.Events():
			if !moved && event.Type == FocusedStateEvent && event.Detail1 == 1 && event.Source.Name == "Start writing" {
				if !event.Source.Editable {
					t.Fatalf("editor focus reported read-only: role %q", event.Source.Role)
				}
				moved = true
				if out, err := exec.CommandContext(ctx, "xdotool", "key", "--clearmodifiers", "Right").CombinedOutput(); err != nil {
					t.Fatalf("move caret: %v %s", err, out)
				}
				continue
			}
			if !moved || event.Type != CaretEvent || event.Source.Role != "paragraph" {
				continue
			}
			if !event.Source.Editable {
				t.Fatal("caret in editable paragraph reported read-only")
			}
			return
		case <-ctx.Done():
			t.Fatal("editor focus or caret event missing")
		}
	}
}

func findRoleReference(t *testing.T, tree *AccessibleTree, role string) ObjectReference {
	t.Helper()
	root, err := tree.Root()
	if err != nil {
		t.Fatal(err)
	}
	pending := []ObjectReference{root}
	for len(pending) != 0 {
		current := pending[0]
		pending = pending[1:]
		snapshot, err := tree.Resolve(current)
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Role == role {
			return current
		}
		for child, ok, err := tree.FirstChild(current); ok || err != nil; child, ok, err = tree.NextSibling(child) {
			if err != nil {
				t.Fatal(err)
			}
			pending = append(pending, child)
		}
	}
	t.Fatalf("no %s in desktop capture", role)
	return ObjectReference{}
}
