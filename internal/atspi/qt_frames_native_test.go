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
	"unicode/utf8"
)

func TestNativeQtNestedFrames(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_QT_FRAMES") == "" {
		t.Skip("requires private Qt nested-frame fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	adapter := New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer adapter.Stop(context.Background())
	if _, err := adapter.CaptureDesktop(ctx); err != nil {
		t.Fatal(err)
	}
	var window ObjectID
	for _, step := range []struct{ key, name string }{
		{"shift+Tab", "User name"}, {"shift+Tab", "Port"},
		{"shift+Tab", "Device Mono"}, {"shift+Tab", "System Alpha"},
		{"Tab", "Device Mono"}, {"Tab", "Port"}, {"Tab", "User name"}, {"Tab", "Next"},
		{"Tab", "System Alpha"}, {"Tab", "Device Mono"},
		{"Tab", "Port"}, {"Tab", "User name"}, {"Tab", "Next"},
	} {
		if output, err := exec.CommandContext(ctx, "xdotool", "key", step.key).CombinedOutput(); err != nil {
			t.Fatalf("key %s: %v %s", step.key, err, output)
		}
		deadline := time.NewTimer(3 * time.Second)
		var focus Event
		waiting := true
		for waiting {
			select {
			case event := <-adapter.Events():
				if event.Type == FocusedStateEvent && event.Detail1 == 1 && event.Source.Name == step.name {
					focus, waiting = event, false
				}
			case <-deadline.C:
				t.Fatalf("focus on %q missing; filtered=%d", step.name, adapter.backgroundEventsFiltered.Load())
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		deadline.Stop()
		if focus.ForegroundMismatch || !focus.Window.Valid() {
			t.Fatalf("focus on %q rejected: window=%+v mismatch=%v", step.name, focus.Window, focus.ForegroundMismatch)
		}
		if window.Valid() && focus.Window != window {
			t.Fatalf("controls have different window owners: %+v and %+v", window, focus.Window)
		}
		window = focus.Window
	}
	// Ending a populated Qt line edit used to freeze the provider during the
	// word-at-caret query, making every later Tab stop silent.
	for _, field := range []struct{ name, word string }{{"User name", "Username"}, {"Port", "64738"}} {
		if err := exec.CommandContext(ctx, "xdotool", "key", "shift+Tab").Run(); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"Home", "End", "ctrl+Left", "ctrl+Right"} {
			if err := exec.CommandContext(ctx, "xdotool", "key", key).Run(); err != nil {
				t.Fatal(err)
			}
			wantOffset := 0
			if key == "End" || key == "ctrl+Right" {
				wantOffset = len(field.word)
			}
			deadline := time.NewTimer(3 * time.Second)
			waiting := true
			for waiting {
				select {
				case event := <-adapter.Events():
					if event.Type == CaretEvent && event.Source.Name == field.name && event.Detail1 == wantOffset {
						if event.Source.CaretWord != field.word || event.ForegroundMismatch || event.Window != window {
							t.Fatalf("%s in %s: word=%q window=%+v mismatch=%v", key, field.name, event.Source.CaretWord, event.Window, event.ForegroundMismatch)
						}
						waiting = false
					}
				case <-deadline.C:
					t.Fatalf("%s caret event missing for %s", key, field.name)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			deadline.Stop()
		}
	}
}

func TestNativeQtWordPrefixes(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_QT_FRAMES") == "" {
		t.Skip("requires private Qt nested-frame fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	adapter := New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer adapter.Stop(context.Background())
	if _, err := adapter.CaptureDesktop(ctx); err != nil {
		t.Fatal(err)
	}
	wait := func(description string, match func(Event) bool) Event {
		t.Helper()
		deadline := time.NewTimer(3 * time.Second)
		defer deadline.Stop()
		for {
			select {
			case event := <-adapter.Events():
				if match(event) {
					return event
				}
			case <-deadline.C:
				t.Fatalf("missing %s", description)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	// The preceding traversal leaves Port focused. Exercise leading symbols,
	// whitespace-only content, and negative settings without changing windows.
	for _, value := range []string{"/", " ", "  ", " / ", "/path", " Username", "_name", ".", "...", ":", "-1"} {
		if err := exec.CommandContext(ctx, "xdotool", "key", "ctrl+a", "BackSpace").Run(); err != nil {
			t.Fatal(err)
		}
		if output, err := exec.CommandContext(ctx, "xdotool", "type", "--clearmodifiers", "--delay", "0", "--", value).CombinedOutput(); err != nil {
			t.Fatalf("type %q: %v %s", value, err, output)
		}
		for _, key := range []string{"Home", "End"} {
			if err := exec.CommandContext(ctx, "xdotool", "key", key).Run(); err != nil {
				t.Fatal(err)
			}
			offset := 0
			if key == "End" {
				offset = len(value)
			}
			event := wait(key+" in "+value, func(event Event) bool {
				return event.Type == CaretEvent && event.Source.Name == "Port" &&
					event.Detail1 == offset && event.Source.TextCaretKnown &&
					event.Source.BrailleCaret == offset && event.Source.Text == strings.TrimSpace(value)
			})
			if event.ForegroundMismatch {
				t.Fatalf("%s in %q lost foreground ownership", key, value)
			}
			if key == "Home" {
				first, _ := utf8.DecodeRuneInString(value)
				if want := strings.TrimSpace(string(first)); event.Source.CaretWord != want {
					t.Fatalf("leading character for %q = %q; want %q", value, event.Source.CaretWord, want)
				}
			}
		}
	}
	if err := exec.CommandContext(ctx, "xdotool", "key", "Tab").Run(); err != nil {
		t.Fatal(err)
	}
	wait("Tab after prefix queries", func(event Event) bool {
		return event.Type == FocusedStateEvent && event.Detail1 == 1 &&
			event.Source.Name == "User name" && !event.ForegroundMismatch
	})
}
