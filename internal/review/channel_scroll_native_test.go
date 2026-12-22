// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

func TestNativeBrowserChannelScroll(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" {
		t.Skip("requires private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	adapter := atspi.New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer adapter.Stop(context.Background())
	if out, err := exec.CommandContext(ctx, "xdotool", "key", "--clearmodifiers", "Tab", "shift+Tab").CombinedOutput(); err != nil {
		t.Fatalf("focus first channel: %v %s", err, out)
	}
	var focus atspi.ObjectID
	for !focus.Valid() {
		select {
		case event := <-adapter.Events():
			if event.Source.Focused && event.Source.Name == "Channel scroll start" {
				focus = event.Source.ID()
			}
		case <-ctx.Done():
			t.Fatal("first channel did not receive focus")
		}
	}
	tree, err := adapter.CaptureDocument(ctx, focus)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := tree.Root()
	view, err := tree.NavigationDocument(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	var target atspi.ObjectReference
	for _, node := range view.Nodes {
		if node.Snapshot.Role == "link" && node.Snapshot.Name == "Channel 11" {
			target = node.Reference
		}
	}
	if !target.Valid() {
		t.Fatal("last initially rendered channel missing")
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cursor.SyncFocus(ctx, target.ID()); err != nil {
		t.Fatal(err)
	}
	if err := adapter.SetDocumentCaretPosition(ctx, target, focus, 0); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case event := <-adapter.Events():
			if event.Type != atspi.AccessibleNameEvent || event.Source.Name != "Later channels loaded" {
				continue
			}
			if move, err := cursor.MoveCaret(ctx, adapter, CaretNextLine); !errors.Is(err, atspi.ErrIncompleteTree) {
				t.Fatalf("leaving scrolled list would skip newly loaded channels: target=%q, %v", move.Position.Snapshot.Name, err)
			}
			refreshed, err := adapter.CaptureDocument(ctx, target.ID())
			if err != nil {
				t.Fatal(err)
			}
			freshCursor, err := NewDocumentCursor(refreshed)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := freshCursor.SyncFocus(ctx, target.ID()); err != nil {
				t.Fatal(err)
			}
			for channel := 12; channel < 24; channel++ {
				move, err := freshCursor.MoveCaret(ctx, adapter, CaretNextLine)
				if err != nil || !move.Moved || move.Position.Snapshot.Role != "link" || move.Position.Snapshot.Name != fmt.Sprintf("Channel %d", channel) {
					t.Fatalf("newly loaded channel %d: target=%q, %v", channel, move.Position.Snapshot.Name, err)
				}
			}
			return
		case <-ctx.Done():
			t.Fatal("caret placement did not scroll the channel list and expose later channels")
		}
	}
}
