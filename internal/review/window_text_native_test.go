// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

func TestNativeGTKWindowStatusBarAndSelection(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_WINDOW_TEXT") != "1" {
		t.Skip("requires private Xvfb/AT-SPI session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	adapter := atspi.New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer adapter.Stop(context.Background())
	fixture := exec.CommandContext(ctx, "/usr/bin/python3", "../../tests/gtk_window_text.py")
	fixture.Stderr = os.Stderr
	if err := fixture.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = fixture.Process.Kill()
		_ = fixture.Wait()
	}()
	xdotool := func(args ...string) {
		t.Helper()
		if output, err := exec.CommandContext(ctx, "xdotool", args...).CombinedOutput(); err != nil {
			t.Fatalf("xdotool %s: %v: %s", args[0], err, output)
		}
	}
	var window string
	for window == "" && ctx.Err() == nil {
		output, err := exec.CommandContext(ctx, "xdotool", "search", "--onlyvisible", "--name", "^Window text probe$").Output()
		if err == nil {
			window, _, _ = strings.Cut(strings.TrimSpace(string(output)), "\n")
		}
		if window == "" {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if window == "" {
		t.Fatal("GTK window did not appear")
	}
	xdotool("windowfocus", window)
	var focus atspi.ObjectID
	for !focus.Valid() {
		select {
		case <-ctx.Done():
			t.Fatal("text view was not focused")
		case event := <-adapter.Events():
			if event.Source.Name == "Document" && event.Source.Focused {
				focus = event.Source.ID()
			}
		}
	}
	go func() {
		for range adapter.Events() {
		}
	}()
	worker, err := NewWorker(adapter, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer worker.Stop(context.Background())
	worker.SyncFocus(focus)

	text, err := worker.ReadWindow(ctx)
	if err != nil || text.Title != "Window text probe" || !slices.Equal(text.Lines, []string{"First line", "Second line", "Line 1, Column 1"}) {
		t.Errorf("window = %q %q, %v", text.Title, text.Lines, err)
	}
	status, err := worker.ReadStatusBar(ctx)
	if err != nil || !slices.Equal(status.Lines, []string{"Line 1, Column 1"}) {
		t.Errorf("status bar = %q, %v", status.Lines, err)
	}
	if selected, err := adapter.ReadSelectedText(ctx, focus); !errors.Is(err, atspi.ErrNoSelection) {
		t.Errorf("selection before selecting = %q, %v", selected, err)
	}
	xdotool("key", "F6")
	for {
		selected, err := adapter.ReadSelectedText(ctx, focus)
		if err == nil && selected == "line\nSecond" {
			return
		}
		if ctx.Err() != nil || err != nil && !errors.Is(err, atspi.ErrNoSelection) {
			t.Fatalf("selection = %q, %v", selected, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
