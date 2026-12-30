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

func TestNativeBrowserAtomicLiveRegion(t *testing.T) {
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
	window, err := exec.CommandContext(ctx, "xdotool", "search", "--onlyvisible", "--name", "Cthulhu Browser Probe").Output()
	if err != nil || len(strings.Fields(string(window))) == 0 {
		t.Fatalf("browser window: %s: %v", window, err)
	}
	if out, err := exec.CommandContext(ctx, "xdotool", "windowfocus", strings.Fields(string(window))[0]).CombinedOutput(); err != nil {
		t.Fatalf("focus: %s: %v", out, err)
	}
	for _, test := range []struct {
		key, marker, want string
		atomic            bool
	}{
		{"F9", "Completed", "Download status: Completed", true},
		{"F10", "Verified", "Account status: Verified", true},
		{"F11", "Inner update", "Inner update", false},
	} {
		t.Run(test.key, func(t *testing.T) {
			if out, err := exec.CommandContext(ctx, "xdotool", "key", test.key).CombinedOutput(); err != nil {
				t.Fatalf("trigger: %s: %v", out, err)
			}
			deadline := time.NewTimer(5 * time.Second)
			defer deadline.Stop()
			for {
				select {
				case event := <-adapter.Events():
					if !event.Source.LiveRegion || (!strings.Contains(event.Source.Text, test.marker) && !strings.Contains(event.Payload, test.marker)) {
						continue
					}
					if event.Source.LiveAtomic != test.atomic || event.Source.LiveAtomic && event.Source.Text != test.want {
						t.Fatalf("atomic=%v text=%q payload=%q; want atomic=%v text=%q", event.Source.LiveAtomic, event.Source.Text, event.Payload, test.atomic, test.want)
					}
					if !test.atomic && strings.Contains(event.Source.Text, "Outer context:") {
						t.Fatalf("crossed atomic=false boundary: %q", event.Source.Text)
					}
					return
				case <-deadline.C:
					t.Fatal("live update missing")
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
		})
	}
	// A busy region must remain silent while its intermediate contents change.
	if out, err := exec.CommandContext(ctx, "xdotool", "key", "F12").CombinedOutput(); err != nil {
		t.Fatalf("busy start: %s %v", out, err)
	}
	quiet := time.NewTimer(200 * time.Millisecond)
quietLoop:
	for {
		select {
		case event := <-adapter.Events():
			if event.Source.LiveRegion && (strings.Contains(event.Source.Text, "Intermediate update") || strings.Contains(event.Payload, "Intermediate update")) {
				t.Fatalf("busy region announced incomplete text: %+v", event)
			}
		case <-quiet.C:
			break quietLoop
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	quiet.Stop()
	if out, err := exec.CommandContext(ctx, "xdotool", "key", "F7").CombinedOutput(); err != nil {
		t.Fatalf("busy complete: %s %v", out, err)
	}
	completion := time.NewTimer(5 * time.Second)
	defer completion.Stop()
	for {
		select {
		case event := <-adapter.Events():
			if event.Source.LiveRegion && strings.Contains(event.Source.Text, "Intermediate update") {
				if event.Type != TextInsertedEvent && event.Type != ChildrenAddedEvent {
					t.Fatalf("live completion changed focus/lifecycle: %+v", event)
				}
				if event.Source.Text != "Busy status: Intermediate update" {
					t.Fatalf("completion text: %q", event.Source.Text)
				}
				return
			}
		case <-completion.C:
			t.Fatal("busy completion missing")
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}

}

func TestNativeBrowserLiveRegionOverride(t *testing.T) {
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
	window, err := exec.CommandContext(ctx, "xdotool", "search", "--onlyvisible", "--name", "Cthulhu Browser Probe").Output()
	if err != nil || len(strings.Fields(string(window))) == 0 {
		t.Fatalf("browser window: %s: %v", window, err)
	}
	if out, err := exec.CommandContext(ctx, "xdotool", "windowfocus", strings.Fields(string(window))[0]).CombinedOutput(); err != nil {
		t.Fatalf("focus: %s: %v", out, err)
	}
	var focus ObjectID
	// update presses a key and returns the politeness reported with its text.
	update := func(key, marker string) string {
		t.Helper()
		if out, err := exec.CommandContext(ctx, "xdotool", "key", key).CombinedOutput(); err != nil {
			t.Fatalf("trigger: %s: %v", out, err)
		}
		for {
			select {
			case event := <-adapter.Events():
				if event.Source.Name == "Start live region probe" {
					focus = event.Source.ID()
				}
				if event.Source.LiveRegion && (strings.Contains(event.Source.Text, marker) || strings.Contains(event.Payload, marker)) {
					return event.Source.LivePoliteness
				}
			case <-ctx.Done():
				t.Fatalf("live update %q missing", marker)
			}
		}
	}
	if got := update("F9", "Completed"); got != "polite" {
		t.Fatalf("page politeness = %q", got)
	}
	if !focus.Valid() {
		t.Fatal("focused button was not reported")
	}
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
	find := func(text string) ObjectID {
		t.Helper()
		for index := len(document.Nodes) - 1; index >= 0; index-- {
			node := document.Nodes[index]
			if strings.Contains(node.Snapshot.Name+node.Snapshot.Text, text) {
				return node.Reference.ID()
			}
		}
		t.Fatalf("missing %q", text)
		return ObjectID{}
	}
	outside, account := find("Start live region probe"), find("Account status:")
	if _, err := adapter.AdvanceLiveRegion(ctx, outside); !errors.Is(err, ErrNotLiveRegion) {
		t.Fatalf("outside a live region: %v", err)
	}
	// The updated text is a different child of the same region.
	if got, err := adapter.AdvanceLiveRegion(ctx, account); err != nil || got != "assertive" {
		t.Fatalf("first change = %q, %v", got, err)
	}
	if got := update("F10", "Verified"); got != "assertive" {
		t.Fatalf("changed region politeness = %q", got)
	}
	if got := update("F11", "Inner update"); got != "polite" {
		t.Fatalf("unrelated region politeness = %q", got)
	}
	for _, want := range []string{"off", "polite", "assertive"} {
		if got, err := adapter.AdvanceLiveRegion(ctx, account); err != nil || got != want {
			t.Fatalf("change = %q, %v; want %q", got, err, want)
		}
	}
}
