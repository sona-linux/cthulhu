// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestNativeWineVirtualDesktopForeground(t *testing.T) {
	publisher := os.Getenv("CTHULHU_WINE_PUBLISHER")
	if publisher == "" {
		t.Skip("requires a Wine Access publisher and private X11/AT-SPI session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	adapter := New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer adapter.Stop(context.Background())

	// The native fixtures use the distribution's Python and Xlib. Copy the
	// actual interpreter, not a PATH-based version-manager shim.
	binary, err := os.ReadFile("/usr/bin/python3")
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	wine := filepath.Join(directory, "wine")
	if err = os.WriteFile(wine, binary, 0700); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(ctx, wine, "../../tests/wine_desktop_fixture.py", publisher, directory)
	command.Env = append(os.Environ(), "WINEPREFIX="+directory)
	command.Stderr = os.Stderr
	input, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = command.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		input.Close()
		if err := command.Wait(); err != nil {
			t.Error(err)
		}
	}()
	if line, err := bufio.NewReader(output).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("Wine desktop fixture: %q, %v", line, err)
	}
	send := func(name, kind string, id int) {
		t.Helper()
		if _, err := fmt.Fprintln(input, name, kind, id); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(name, kind string, mismatch bool) Event {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case event := <-adapter.Events():
				actualName := event.Source.Name
				if event.Type == WindowActivatedEvent {
					actualName = event.WindowTitle
				}
				if actualName != name || event.Type != kind || (kind == FocusedStateEvent && event.Detail1 == 0) {
					continue
				}
				if event.ForegroundMismatch != mismatch {
					t.Fatalf("%s %s: mismatch=%v want %v (%+v)", name, kind, event.ForegroundMismatch, mismatch, event.ForegroundCheck)
				}
				return event
			case <-deadline:
				t.Fatalf("missing %s %s; foreground %+v", name, kind, adapter.Foreground())
			}
		}
	}
	if _, err := adapter.CaptureDesktop(ctx); err != nil {
		t.Fatal(err)
	}
	send("First", "foreground", 2)
	first := wait("First", WindowActivatedEvent, false)
	send("First", "focus", 3)
	wait("First control", FocusedStateEvent, false)
	send("First", "foreground", 0)
	// The outer X11 client has not changed. An inactive old frame must
	// no longer inherit foreground ownership from its cached ObjectID.
	wait("First", WindowDeactivatedEvent, true)
	filtered := adapter.backgroundEventsFiltered.Load()
	send("First", "focus", 0)
	send("First", "focus", 3)
	deadline := time.Now().Add(5 * time.Second)
	for adapter.backgroundEventsFiltered.Load() == filtered {
		if time.Now().After(deadline) {
			t.Fatal("delayed focus from the inactive first frame was not filtered")
		}
		time.Sleep(10 * time.Millisecond)
	}
	send("Second", "foreground", 2)
	second := wait("Second", WindowActivatedEvent, false)
	if first.Window.BusName == second.Window.BusName || first.Foreground.Client.Window != second.Foreground.Client.Window {
		t.Fatal("fixture did not switch publishers within one X11 desktop")
	}
	send("Second", "focus", 3)
	wait("Second control", FocusedStateEvent, false)
	send("Second", "foreground", 0)
	wait("Second", WindowDeactivatedEvent, true)
	send("First", "foreground", 2)
	wait("First", WindowActivatedEvent, false)
	send("First", "focus", 0)
	send("First", "focus", 3)
	wait("First control", FocusedStateEvent, false)
}
