// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"
)

func TestNativeWindowTitleDiscovery(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_WINDOW_TITLES") != "1" {
		t.Skip("isolated Xvfb fixture only")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fixture := exec.CommandContext(ctx, "python3", "-u", "../../../tests/window_title_fixture.py")
	stdin, err := fixture.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := fixture.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	fixture.Stderr = os.Stderr
	if err = fixture.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { stdin.Close(); fixture.Wait() }()
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() {
		t.Fatal("fixture did not start")
	}
	var windows map[string]uint64
	if err = json.Unmarshal(scanner.Bytes(), &windows); err != nil {
		t.Fatal(err)
	}
	command := func(action, window, title string) {
		t.Helper()
		data, _ := json.Marshal(map[string]string{"action": action, "window": window, "title": title})
		if _, err = stdin.Write(append(data, '\n')); err != nil {
			t.Fatal(err)
		}
		if !scanner.Scan() || scanner.Text() != "ready" {
			t.Fatal("fixture command failed")
		}
	}
	reader := OpenForegroundReader()
	if reader == nil {
		t.Fatal("cannot open X11")
	}
	defer reader.Close()
	// Flatpak's _NET_WM_PID is in a different namespace from the AT-SPI
	// provider. XRes must identify the actual local connection owner instead.
	xres := os.Getenv("CTHULHU_XRES_DISABLED") != "1"
	if reader.clientPIDs != xres {
		t.Fatalf("XRes client PID support = %v; want %v", reader.clientPIDs, xres)
	}
	checkPID := func(property int) {
		t.Helper()
		want := property
		if xres {
			want = fixture.Process.Pid
		}
		foreground := reader.Read()
		if foreground.PID != want || foreground.PropertyPID != property {
			t.Fatalf("foreground = %+v; want PID %d and property %d", foreground, want, property)
		}
	}
	checkPID(0)
	command("pid", "normal", "252")
	checkPID(252)
	checkPID(252) // cached reads must retain the host identity
	command("pid", "normal", "253")
	checkPID(253)
	command("empty", "normal", "")
	if foreground := reader.Read(); foreground.Window != 0 || foreground.PID != 0 || foreground.PropertyPID != 0 {
		t.Fatalf("empty workspace retained a client: %+v", foreground)
	}
	command("activate", "normal", "")
	checkPID(253)
	applications := reader.ApplicationWindows()
	var foundExample, foundGame bool
	for _, application := range applications {
		switch application.Application {
		case "example":
			foundExample = true
		case "game.exe":
			foundGame = application.Wine
		case "wine-access.exe", "cthulhu-wine-access.exe", "hidden.exe":
			t.Fatalf("infrastructure/hidden Wine window listed: %+v", application)
		}
	}
	if !foundExample || !foundGame {
		t.Fatalf("running applications incomplete: %+v", applications)
	}
	expect := func(window, titledWindow, title, application string) {
		t.Helper()
		foreground := reader.Read()
		value := reader.ReadTitle(foreground.Window)
		if value.Window != windows[window] || value.TitleWindow != windows[titledWindow] || value.Title != title || value.Application != application {
			t.Fatalf("title = %+v; want %s/%s %q application %q", value, window, titledWindow, title, application)
		}
	}
	expect("normal", "normal", "Example title", "example")
	command("title", "normal", "Unicode café 日本語")
	expect("normal", "normal", "Unicode café 日本語", "example")
	command("legacy", "normal", "Legacy title")
	expect("normal", "normal", "Legacy title", "example")
	command("activate", "desktop", "")
	checkPID(0)
	command("focus", "control", "")
	expect("desktop", "game", "Wine game", "game.exe")
	command("title", "game", "Wine game loading")
	expect("desktop", "game", "Wine game loading", "game.exe")
	command("focus", "second", "")
	expect("desktop", "second", "Wine dialog", "game.exe")
	command("focus", "unrelated", "")
	expect("desktop", "game", "Wine game loading", "game.exe")
	command("hide", "game", "")
	expect("desktop", "second", "Wine dialog", "game.exe")
	command("destroy", "desktop", "")
	if foreground := reader.Read(); foreground.Window != 0 || foreground.PID != 0 {
		t.Fatalf("destroyed window retained a client: %+v", foreground)
	}
	if value := reader.ReadTitle(windows["desktop"]); value != (WindowTitle{}) {
		t.Fatalf("destroyed desktop = %+v", value)
	}
	command("activate", "normal", "")
	checkPID(253)
	expect("normal", "normal", "Legacy title", "example")
}
