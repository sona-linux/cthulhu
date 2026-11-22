// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
)

// The focused xev window stands in for a local application: it must receive
// nothing while keys are captured for a remote peer. Keys are synthetic XTEST
// events on a private display; physical keyboards are not exercised.
// Run only through tests/native_remote_input.py.
func TestNativeRemoteCaptureForwardsBypassesAndEscapes(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_REMOTE_INPUT") != "1" {
		t.Skip("requires private Remote input harness")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	log, err := os.CreateTemp(t.TempDir(), "keys-")
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	probe := exec.CommandContext(ctx, "stdbuf", "-oL", "xev", "-name", "Remote capture probe", "-event", "keyboard")
	probe.Stdout = log
	if err := probe.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = probe.Process.Kill(); _ = probe.Wait() }()
	var window string
	for window == "" {
		data, err := exec.CommandContext(ctx, "xdotool", "search", "--onlyvisible", "--name", "^Remote capture probe$").Output()
		if err == nil {
			window = strings.TrimSpace(string(data))
		}
		if ctx.Err() != nil {
			t.Fatal("probe did not open")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := exec.CommandContext(ctx, "xdotool", "windowfocus", window).Run(); err != nil {
		t.Fatal(err)
	}
	listener := NewCommands([]string{"Insert", "KP_Insert"}, input.DesktopKeyboardLayout)
	if err := listener.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer listener.Stop(context.Background())
	const toggle = input.Command("tentacle/remote-1/toggle-remote-focus")
	if err := listener.SetTentacleBindings(ctx, []input.BindingOverride{{Layout: input.DesktopKeyboardLayout, Scope: "global", Command: toggle, Keys: []string{"Cthulhu+Ctrl+r"}}}); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		if data, err := exec.CommandContext(ctx, "xdotool", args...).CombinedOutput(); err != nil {
			t.Fatalf("xdotool %v: %v %s", args, err, data)
		}
	}
	_, events, err := listener.BeginRemoteCapture(ctx, "tentacle/remote-1/")
	if err != nil {
		t.Fatal(err)
	}
	if !listener.RemoteCaptureActive() || !listener.CommandGrabActive() {
		t.Fatal("capture not reported active")
	}
	next := func() input.RemoteCaptureEvent {
		t.Helper()
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("capture stream closed early")
			}
			return event
		case err := <-listener.Failures():
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal("missing capture event")
		}
		return input.RemoteCaptureEvent{}
	}
	expect := func(name string, pressed, named bool) uint8 {
		t.Helper()
		event := next()
		if event.Key == nil || event.Key.Pressed != pressed || event.Key.Repeat || named && event.Key.Name != name || !named && event.Key.Name != "" {
			t.Fatalf("event %+v, want %s pressed=%t", event, name, pressed)
		}
		return event.Key.Code
	}
	run("key", "a")
	a := expect("a", true, true)
	if expect("", false, false) != a {
		t.Fatal("release paired with another keycode")
	}
	// The same physical keypad key changes identity with Num Lock. Lock changes
	// during a held key must not lose its release or make KP_0 a
	// reader modifier. No local lock speech may interrupt the peer's output.
	remoteNativeState(t, "num-off")
	run("key", "KP_End")
	keypad := expect("KP_End", true, true)
	if expect("", false, false) != keypad {
		t.Fatal("keypad navigation release changed code")
	}
	remoteNativeState(t, "num-on")
	run("keydown", "KP_End")
	if expect("KP_1", true, true) != keypad {
		t.Fatal("Num Lock changed physical keypad code")
	}
	remoteNativeState(t, "num-off")
	run("keyup", "KP_End")
	if expect("", false, false) != keypad {
		t.Fatal("Num Lock change lost held keypad release")
	}
	remoteNativeState(t, "num-on")
	for _, key := range []struct{ physical, name string }{
		{"KP_Insert", "KP_0"}, {"KP_End", "KP_1"}, {"KP_Down", "KP_2"},
		{"KP_Next", "KP_3"}, {"KP_Left", "KP_4"}, {"KP_Begin", "KP_5"},
		{"KP_Right", "KP_6"}, {"KP_Home", "KP_7"}, {"KP_Up", "KP_8"},
		{"KP_Prior", "KP_9"}, {"KP_Delete", "KP_Decimal"},
	} {
		run("key", key.physical)
		code := expect(key.name, true, true)
		if expect("", false, false) != code {
			t.Fatalf("numeric %s release changed code", key.name)
		}
	}
	run("key", "KP_Insert")
	zero := expect("KP_0", true, true)
	if expect("", false, false) != zero {
		t.Fatal("numeric keypad zero was treated as a modifier")
	}
	run("key", "KP_Insert+ctrl+r")
	expect("KP_0", true, true)
	expect("Control_L", true, true)
	expect("r", true, true)
	expect("", false, false)
	expect("", false, false)
	expect("", false, false)
	remoteNativeState(t, "num-off")
	// A key event is a barrier behind the XKB notifications above.
	run("key", "c")
	expect("c", true, true)
	expect("", false, false)
	select {
	case state := <-listener.LockStates():
		t.Fatalf("local lock feedback during Remote capture: %+v", state)
	default:
	}
	run("key", "shift+Tab")
	shift := expect("Shift_L", true, true)
	tab := expect("Tab", true, true)
	r1, r2 := expect("", false, false), expect("", false, false)
	if r1 == r2 || (r1 != shift && r1 != tab) || (r2 != shift && r2 != tab) {
		t.Fatal("Shift+Tab releases changed", shift, tab, r1, r2)
	}
	// A reader command chord goes to the remote reader.
	run("key", "Insert+t")
	expect("Insert", true, true)
	expect("t", true, true)
	expect("", false, false)
	expect("", false, false)
	// Media keys are forwarded.
	run("key", "XF86AudioMute")
	if mute := expect("XF86AudioMute", true, true); expect("", false, false) != mute {
		t.Fatal("media key release paired with another keycode")
	}
	// Unsupported keys are consumed locally, not forwarded.
	run("key", "XF86Eject")
	// Remote's own shortcut stays local: it withdraws the forwarded prefix and
	// returns the keyboard here without running the command.
	run("key", "Insert+ctrl+r")
	insert := expect("Insert", true, true)
	control := expect("Control_L", true, true)
	if expect("", false, false) != control || expect("", false, false) != insert {
		t.Fatal("prefix not withdrawn newest first")
	}
	if event := next(); event.Ended != "requested" {
		t.Fatalf("shortcut end event = %+v", event)
	}
	select {
	case event := <-listener.Commands():
		t.Fatalf("shortcut ran %s during remote focus", event.Command)
	default:
	}
	if _, ok := <-events; ok {
		t.Fatal("capture stream stayed open after shortcut")
	}
	for listener.RemoteCaptureActive() {
		if ctx.Err() != nil {
			t.Fatal("shortcut did not end capture")
		}
		time.Sleep(time.Millisecond)
	}
	session, events, err := listener.BeginRemoteCapture(ctx, "tentacle/remote-1/")
	if err != nil {
		t.Fatal(err)
	}
	run("key", "F11")
	if event := next(); event.Ended != "escape" {
		t.Fatalf("escape event = %+v", event)
	}
	if _, ok := <-events; ok {
		t.Fatal("capture stream stayed open after escape")
	}
	for listener.RemoteCaptureActive() || listener.CommandGrabActive() {
		if ctx.Err() != nil {
			t.Fatal("escape did not release the grab")
		}
		time.Sleep(time.Millisecond)
	}
	if listener.EndRemoteCapture(ctx, session) != nil {
		t.Fatal("ending a finished session failed")
	}
	run("key", "b")
	// Lock feedback resumes after capture, without replaying remote changes.
	run("key", "Num_Lock")
	select {
	case state := <-listener.LockStates():
		if state.Name != "Num Lock" || !state.Locked {
			t.Fatalf("local lock feedback after capture: %+v", state)
		}
	case <-ctx.Done():
		t.Fatal("lock feedback did not resume after capture")
	}
	remoteNativeState(t, "num-off")

	// Reader policy ends capture with keys held, releasing them remotely and
	// keeping the grab until the physical release.
	second, events, err := listener.BeginRemoteCapture(ctx, "tentacle/remote-1/")
	if err != nil || second == session {
		t.Fatal("fresh capture refused", err)
	}
	run("keydown", "Control_L")
	control = expect("Control_L", true, true)
	listener.SetSecureInputActive(true)
	if expect("", false, false) != control {
		t.Fatal("policy end did not release the owned modifier")
	}
	if event := next(); event.Ended != "local" {
		t.Fatalf("policy end event = %+v", event)
	}
	run("keyup", "Control_L")
	listener.SetSecureInputActive(false)
	if _, _, err := listener.BeginRemoteCapture(ctx, "invalid"); err == nil {
		t.Fatal("invalid prefix accepted")
	}
	time.Sleep(100 * time.Millisecond)
	data, _ := os.ReadFile(log.Name())
	text := string(data)
	if !strings.Contains(text, "(keysym 0x62, b)") {
		t.Fatal("probe never received input after capture; log:", text)
	}
	for _, leaked := range []string{"(keysym 0x61, a)", "(keysym 0xff09, Tab)", "(keysym 0x74, t)", "(keysym 0x72, r)", "(keysym 0xffc8, F11)"} {
		if strings.Contains(text, leaked) {
			t.Fatalf("captured key %s reached the local application", leaked)
		}
	}

	// Shutdown with a capture active and a key held must still end the
	// capture: the owned key is released, Ended is delivered, the stream
	// closes, and RemoteCaptureActive does not stick. Ending again through
	// a fresh owner path must stay harmless.
	third, events, err := listener.BeginRemoteCapture(ctx, "tentacle/remote-1/")
	if err != nil || third == second {
		t.Fatal("shutdown capture refused", err)
	}
	run("keydown", "Control_L")
	control = expect("Control_L", true, true)
	if err := listener.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if expect("", false, false) != control {
		t.Fatal("shutdown did not release the owned modifier")
	}
	if event := next(); event.Ended != "local" {
		t.Fatalf("shutdown end event = %+v", event)
	}
	select {
	case event, ok := <-events:
		if ok {
			t.Fatalf("capture stream stayed open after shutdown: %+v", event)
		}
	case <-ctx.Done():
		t.Fatal("capture stream did not close after shutdown")
	}
	if listener.RemoteCaptureActive() {
		t.Fatal("remote capture still active after shutdown")
	}
	if err := listener.Stop(context.Background()); err != nil {
		t.Fatal("second stop failed", err)
	}
	run("keyup", "Control_L")
}
