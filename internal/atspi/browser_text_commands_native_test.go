// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestNativeBrowserSelectedTextAndLinks(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" {
		t.Skip("requires private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	adapter := New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := adapter.Stop(stop); err != nil {
			t.Error(err)
		}
	}()
	key := func(name string) {
		t.Helper()
		if out, err := exec.CommandContext(ctx, "xdotool", "key", name).CombinedOutput(); err != nil {
			t.Fatalf("key %s: %s: %v", name, out, err)
		}
	}
	focused := func(match func(Snapshot) bool) (ObjectID, bool) {
		timer := time.NewTimer(300 * time.Millisecond)
		defer timer.Stop()
		for {
			select {
			case event := <-adapter.Events():
				if match(event.Source) {
					return event.Source.ID(), true
				}
			case <-timer.C:
				return ObjectID{}, false
			}
		}
	}
	var focus ObjectID
	for found := false; !found; {
		if ctx.Err() != nil {
			t.Fatal("fixture heading was not focused")
		}
		key("Tab")
		focus, found = focused(func(source Snapshot) bool { return source.Name == "Discussion start" })
	}
	// The page applies a selection after the key returns.
	expect := func(object ObjectID, want string, wantErr error) {
		t.Helper()
		var got string
		var err error
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			got, err = adapter.ReadSelectedText(ctx, object)
			if errors.Is(err, wantErr) && strings.Join(strings.Fields(got), " ") == want {
				return
			}
		}
		t.Fatalf("selection = %q, %v; want %q, %v", got, err, want, wantErr)
	}
	expect(focus, "", ErrNoSelection)
	key("F6")
	expect(focus, "page text with a plain link inside. • Item one • Item two After the", nil)
	key("F9")
	expect(focus, "plain", nil)
	key("F8")
	expect(focus, "", ErrNoSelection)

	tree, err := adapter.CaptureDocument(ctx, focus)
	if err != nil {
		t.Fatal(err)
	}
	reference, err := tree.Reference(focus)
	if err != nil {
		t.Fatal(err)
	}
	document, err := tree.Document(ctx, reference)
	if err != nil {
		t.Fatal(err)
	}
	find := func(role, text string) ObjectID {
		t.Helper()
		for index := len(document.Nodes) - 1; index >= 0; index-- {
			snapshot := document.Nodes[index].Snapshot
			if (role == "" || snapshot.Role == role) && strings.Contains(snapshot.Name+snapshot.Text, text) {
				return snapshot.ID()
			}
		}
		t.Fatalf("missing %s %q", role, text)
		return ObjectID{}
	}
	for _, test := range []struct {
		object ObjectID
		want   string
		err    error
	}{
		{find("link", "a plain link"), "https://example.org/plain?q=1", nil},
		{find("", "a plain link"), "https://example.org/plain?q=1", nil}, // Text inside the link.
		{find("heading", "Linked heading"), "https://example.org/heading", nil},
		{find("link", "Write to us"), "mailto:user@example.org", nil},
		{find("", "Item one"), "", ErrNotLink},
		{focus, "", ErrNotLink},
	} {
		if got, err := adapter.ReadLinkAddress(ctx, test.object, 0); got != test.want || !errors.Is(err, test.err) {
			t.Errorf("address of %s = %q, %v; want %q, %v", test.object.Path, got, err, test.want, test.err)
		}
	}

	key("F10")
	field, ok := focused(func(source Snapshot) bool { return source.Role == "entry" && source.Focused })
	if !ok {
		t.Fatal("edit field was not focused")
	}
	expect(field, "words", nil)
	key("F11")
	secret, ok := focused(func(source Snapshot) bool { return source.Role == "password text" })
	if !ok {
		t.Fatal("password field was not focused")
	}
	expect(secret, "", ErrNoSelection)
}
