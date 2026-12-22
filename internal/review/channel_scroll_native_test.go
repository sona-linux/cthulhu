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

type channelScrollReader struct {
	*atspi.Adapter
	checks int
}

func (reader *channelScrollReader) ValidateDocumentBranchOrder(ctx context.Context, parent, child atspi.ObjectReference) error {
	reader.checks++
	return reader.Adapter.ValidateDocumentBranchOrder(ctx, parent, child)
}

func TestNativeBrowserChannelScroll(t *testing.T) {
	testNativeBrowserChannelScroll(t, false)
}

func TestNativeBrowserChannelScrollEnd(t *testing.T) {
	testNativeBrowserChannelScroll(t, true)
}

func testNativeBrowserChannelScroll(t *testing.T, atEnd bool) {
	t.Helper()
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
	if atEnd {
		if out, err := exec.CommandContext(ctx, "xdotool", "key", "F9").CombinedOutput(); err != nil {
			t.Fatalf("remove following control: %v %s", err, out)
		}
		for {
			select {
			case event := <-adapter.Events():
				if event.Type != atspi.AccessibleNameEvent || event.Source.Name != "End layout ready" {
					continue
				}
			case <-ctx.Done():
				t.Fatal("end-of-document list layout did not become ready")
			}
			break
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
			reader := &channelScrollReader{Adapter: adapter}
			if move, err := cursor.MoveCaret(ctx, reader, CaretNextLine); !errors.Is(err, atspi.ErrIncompleteTree) || reader.checks != 1 {
				t.Fatalf("leaving scrolled list would skip newly loaded channels: target=%q, probes=%d, %v", move.Position.Snapshot.Name, reader.checks, err)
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
			move, err := freshCursor.MoveCaret(ctx, adapter, CaretNextLine)
			if atEnd {
				if err != nil || move.Moved {
					t.Fatalf("stable end of list: moved=%t, %v", move.Moved, err)
				}
				move, err = freshCursor.MoveCaret(ctx, adapter, CaretPreviousLine)
				if err != nil || !move.Moved || move.Position.Snapshot.Name != "Channel 22" {
					t.Fatalf("reverse from end of list: target=%q, %v", move.Position.Snapshot.Name, err)
				}
			} else if err != nil || !move.Moved || move.Position.Snapshot.Name != "New mentions" {
				t.Fatalf("following control after all channels: target=%q, %v", move.Position.Snapshot.Name, err)
			}
			return
		case <-ctx.Done():
			t.Fatal("caret placement did not scroll the channel list and expose later channels")
		}
	}
}
