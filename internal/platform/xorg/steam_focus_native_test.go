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

func TestNativeSteamFocusRepair(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_STEAM_FOCUS") != "1" {
		t.Skip("requires private X11 Steam fixture")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fixture := exec.CommandContext(ctx, "python3", "-u", "../../../tests/steam_focus_fixture.py")
	stdin, err := fixture.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := fixture.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	fixture.Stderr = os.Stderr
	if err := fixture.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { stdin.Close(); fixture.Wait() }()
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() {
		t.Fatal("Steam fixture did not start")
	}
	var windows map[string]uint64
	if err := json.Unmarshal(scanner.Bytes(), &windows); err != nil {
		t.Fatal(err)
	}
	command := func(action, window string) {
		t.Helper()
		data, _ := json.Marshal(map[string]string{"action": action, "window": window})
		if _, err := stdin.Write(append(data, '\n')); err != nil {
			t.Fatal(err)
		}
		if !scanner.Scan() || scanner.Text() != "ready" {
			t.Fatal("Steam fixture command failed")
		}
	}
	key := func(action, name string) {
		t.Helper()
		if out, err := exec.CommandContext(ctx, "xdotool", action, name).CombinedOutput(); err != nil {
			t.Fatalf("key: %v %s", err, out)
		}
	}
	reader := OpenForegroundReader()
	if reader == nil {
		t.Fatal("cannot open private X11 display")
	}
	defer reader.Close()
	readSteam := func() steamFocusSample {
		t.Helper()
		match, sample := read_command_focus(reader.display, true)
		if match != 2 {
			t.Fatalf("Steam/ordinary window XTerm match = %d", match)
		}
		return sample
	}
	match, disabled := read_command_focus(reader.display, false)
	if match != 2 || disabled != (steamFocusSample{}) {
		t.Fatalf("disabled Steam sampling = %d, %+v", match, disabled)
	}
	sample := readSteam()
	if !sample.steam || !sample.innerFocus || sample.focus != windows["browser"] {
		t.Fatalf("initial browser focus not recognized: %+v", sample)
	}
	repair := steamFocusRepair{}
	repair.observe(sample)
	roundTrip := func() uint64 {
		t.Helper()
		command("activate", "other")
		other := readSteam()
		if !other.known || other.window != windows["other"] || other.steam || other.focus != 0 || other.pid != 0 {
			t.Fatalf("ordinary window queried Steam details: %+v", other)
		}
		repair.observe(other)
		command("activate", "steam")
		if target := repair.observe(readSteam()); target != 0 {
			t.Fatal("Steam restoration grace sample was skipped")
		}
		return repair.observe(readSteam())
	}
	target := roundTrip()
	if target != windows["browser"] || !restore_steam_focus(reader.display, sample.window, sample.pid, target) {
		t.Fatal("main browser keyboard focus was not repaired")
	}
	key("key", "Escape")
	data, _ := json.Marshal(map[string]string{"action": "events"})
	if _, err := stdin.Write(append(data, '\n')); err != nil {
		t.Fatal(err)
	}
	if !scanner.Scan() {
		t.Fatal("fixture key delivery missing")
	}
	var events []struct {
		Window  uint64
		Pressed bool
		Escape  bool
	}
	if err := json.Unmarshal(scanner.Bytes(), &events); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || !events[0].Escape || !events[0].Pressed || !events[1].Escape || events[1].Pressed ||
		events[0].Window != target || events[1].Window != target {
		t.Fatalf("Escape was not delivered to restored browser: %+v", events)
	}
	command("focus", "popup")
	if target := repair.observe(readSteam()); target != 0 {
		t.Fatal("valid popup focus was overridden")
	}
	target = roundTrip()
	if target != windows["popup"] || !restore_steam_focus(reader.display, sample.window, sample.pid, target) {
		t.Fatal("popup keyboard focus was not repaired")
	}
	command("focus", "browser")
	if restore_steam_focus(reader.display, sample.window, sample.pid, target) {
		t.Fatal("valid search/control browser focus was overridden")
	}
	command("activate", "steam")
	key("keydown", "Control_L")
	blocked := restore_steam_focus(reader.display, sample.window, sample.pid, target)
	key("keyup", "Control_L")
	if blocked {
		t.Fatal("focus moved while a physical modifier was held")
	}
	command("activate", "other")
	if restore_steam_focus(reader.display, sample.window, sample.pid, target) {
		t.Fatal("repair stole focus from another application")
	}
	command("activate", "steam")
	if restore_steam_focus(reader.display, sample.window, sample.pid, windows["otherChild"]) {
		t.Fatal("repair targeted an unrelated child")
	}
	command("unmap", "popupHost")
	if restore_steam_focus(reader.display, sample.window, sample.pid, target) {
		t.Fatal("repair focused a hidden popup")
	}
	command("map", "popupHost")
	command("pid", "popup")
	if restore_steam_focus(reader.display, sample.window, sample.pid, target) {
		t.Fatal("repair focused a child from a different process")
	}
	command("destroy", "popup")
	if restore_steam_focus(reader.display, sample.window, sample.pid, target) {
		t.Fatal("repair focused a destroyed popup")
	}
	command("class", "steam")
	if readSteam().steam || restore_steam_focus(reader.display, sample.window, sample.pid, windows["browser"]) {
		t.Fatal("repair changed focus in an ordinary application")
	}
	command("xterm", "steam")
	match, terminal := read_command_focus(reader.display, true)
	if match != 1 || !terminal.known || terminal.steam || terminal.focus != 0 {
		t.Fatalf("XTerm class change = %d, %+v", match, terminal)
	}
	command("unknown", "steam")
	match, unknown := read_command_focus(reader.display, true)
	if match != 0 || unknown != (steamFocusSample{}) {
		t.Fatalf("unknown foreground = %d, %+v", match, unknown)
	}
}
