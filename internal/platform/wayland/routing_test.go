// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package wayland

import (
	"context"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
	"github.com/godbus/dbus/v5"
)

func test_owner(t *testing.T, layout input.KeyboardLayout, modifiers ...string) *keyboardOwner {
	t.Helper()
	keyboard := New(modifiers, layout, nil)
	policy := keyboardPolicy{enabled: true}
	symbols, _, bindings := make_grabs(keyboard.configuration, policy)
	return &keyboardOwner{keyboard: keyboard, configuration: keyboard.configuration, policy: policy,
		bindings: bindings, router: input.NewCommandRouter(symbols, bindings), held: make(map[uint16]uint32), captured: make(map[uint16]bool), started: time.Now()}
}

func send_key(t *testing.T, owner *keyboardOwner, symbol uint32, code uint16, state uint32, released bool) {
	t.Helper()
	if err := owner.handle_key(keyEvent{symbol: symbol, code: code, state: state, released: released}); err != nil {
		t.Fatal(err)
	}
}

func next_command(t *testing.T, keyboard *Keyboard, command input.Command) input.CommandEvent {
	t.Helper()
	select {
	case event := <-keyboard.commands:
		if event.Command != command {
			t.Fatalf("command = %q, want %q", event.Command, command)
		}
		return event
	default:
		t.Fatalf("missing command %q", command)
	}
	return input.CommandEvent{}
}

func TestReaderChordsDispatchOnceAndReleaseBothOrders(t *testing.T) {
	for _, modifier := range []struct {
		name   string
		symbol uint32
	}{{"Insert", 0xff63}, {"KP_Insert", 0xff9e}, {"KP_Insert", 0xffb0}, {"Caps_Lock", 0xffe5}} {
		for _, modifierFirst := range []bool{false, true} {
			owner := test_owner(t, input.DesktopKeyboardLayout, modifier.name)
			send_key(t, owner, modifier.symbol, 118, 0, false)
			send_key(t, owner, 's', 39, 0, false)
			send_key(t, owner, 's', 39, 0, false)
			event := next_command(t, owner.keyboard, input.CycleSpeechMode)
			if !event.Chord.CthulhuModifier || event.Timestamp == 0 {
				t.Fatal("missing chord identity")
			}
			if modifierFirst {
				send_key(t, owner, modifier.symbol, 118, 0, true)
			}
			send_key(t, owner, 's', 39, 0, true)
			if !modifierFirst {
				send_key(t, owner, modifier.symbol, 118, 0, true)
			}
			if owner.keyboard.active.Load() || len(owner.held) != 0 || len(owner.keyboard.commands) != 0 {
				t.Fatal("repeat or held state survived release")
			}
			send_key(t, owner, 's', 39, 0, false)
			if len(owner.keyboard.commands) != 0 {
				t.Fatal("plain typing became a command")
			}
		}
	}
}

func TestTypingIntentModifiersRepeatsAndHighKeycodes(t *testing.T) {
	owner := test_owner(t, input.DesktopKeyboardLayout, "Insert")
	send_key(t, owner, 0xffe3, 37, 0, false)
	send_key(t, owner, 0xff53, 114, 4, false)
	if owner.keyboard.intent.RecentIntent() != input.WordIntent {
		t.Fatal("Control+Right lost editing intent")
	}
	send_key(t, owner, 0xff53, 114, 4, false)
	for index := 0; index < 3; index++ {
		event := <-owner.keyboard.events
		if event.Repeat != (index == 2) {
			t.Fatalf("repeat for event %d = %v", index, event.Repeat)
		}
	}
	if len(owner.keyboard.commands) != 0 {
		t.Fatal("typing was routed as a command")
	}
	send_key(t, owner, 'x', 293, 0, false) // Must never alias physical Control at 37.
	if len(owner.keyboard.events) != 0 || owner.keyboard.overflow.Load() != 1 {
		t.Fatal("wide keycode was truncated")
	}
}

func TestBrowseCaseLocksAndFocusedButton(t *testing.T) {
	configuration := keyboardConfiguration{layout: input.DesktopKeyboardLayout, modifiers: []string{"Insert"}}
	for _, mask := range []uint32{0, 2, 16, 18} {
		policy := keyboardPolicy{enabled: true, browse: true}
		symbols, grabs, bindings := make_grabs(configuration, policy)
		owner := test_owner(t, configuration.layout, "Insert")
		owner.bindings, owner.policy, owner.router = bindings, policy, input.NewCommandRouter(symbols, bindings)
		send_key(t, owner, 'H', 43, mask|1, false)
		next_command(t, owner.keyboard, input.DocumentPreviousHeading)
		send_key(t, owner, 'h', 43, mask, true)
		if len(owner.held) != 0 {
			t.Fatal("changed release symbol left a key held")
		}
		found := false
		for _, grab := range grabs {
			if grab == (keyGrab{'H', mask | 1}) {
				found = true
			}
		}
		if !found {
			t.Fatal("shifted heading grab missing")
		}
	}
	_, grabs, bindings := make_grabs(configuration, keyboardPolicy{enabled: true, browse: true, button: true})
	if bindings[input.CommandChord{Symbol: 0xff0d}] != "" {
		t.Fatal("native Return still activates document")
	}
	for _, grab := range grabs {
		if grab.Symbol == 0xff0d {
			t.Fatal("native button Return remains grabbed")
		}
	}
	modifiers, grabs, _ := make_grabs(configuration, keyboardPolicy{secure: true, enabled: true, browse: true})
	if len(modifiers) != 0 || len(grabs) != 0 {
		t.Fatal("secure input retains grabs")
	}
}

func TestLearnModeAndSecureReset(t *testing.T) {
	owner := test_owner(t, input.LaptopKeyboardLayout, "Insert")
	send_key(t, owner, 0xff63, 118, 0, false)
	send_key(t, owner, 'h', 43, 0, false)
	if !next_command(t, owner.keyboard, input.ToggleLearnMode).LearnModeStarted {
		t.Fatal("learn mode did not begin")
	}
	send_key(t, owner, 'h', 43, 0, true)
	send_key(t, owner, 0xff63, 118, 0, true)
	owner.policy.learn = true // The protocol owner installs its full grab after release.
	send_key(t, owner, 'q', 24, 0, false)
	next_command(t, owner.keyboard, input.LearnKey)
	send_key(t, owner, 'q', 24, 0, true)
	send_key(t, owner, 0xff1b, 9, 0, false)
	if next_command(t, owner.keyboard, input.ToggleLearnMode).LearnModeStarted {
		t.Fatal("Escape restarted learn mode")
	}
	if owner.learning {
		t.Fatal("Escape left learn mode active")
	}
	owner.keyboard.SetSecureInputActive(true)
	send_key(t, owner, 'p', 33, 0, false)
	if len(owner.keyboard.events) != 0 || len(owner.keyboard.commands) != 0 {
		t.Fatal("secure input leaked output")
	}
}

func TestSignalQueueBoundedOrderedAndSecureGeneration(t *testing.T) {
	keyboard := New([]string{"Insert"}, input.DesktopKeyboardLayout, nil)
	queue := &signalQueue{keyboard: keyboard, signals: make(chan queuedSignal, 2), overflow: make(chan struct{})}
	for index := 0; index < 3; index++ {
		queue.DeliverSignal("", "", &dbus.Signal{Path: managerPath, Name: monitorInterface + ".KeyEvent", Body: []any{uint32(index)}})
	}
	select {
	case <-queue.overflow:
	default:
		t.Fatal("overflow did not fail closed")
	}
	for index := 0; index < 2; index++ {
		if (<-queue.signals).signal.Body[0] != uint32(index) {
			t.Fatal("signal order changed")
		}
	}
	keyboard.SetSecureInputActive(true)
	queue.DeliverSignal("", "", &dbus.Signal{Path: managerPath, Name: monitorInterface + ".KeyEvent"})
	if len(queue.signals) != 0 {
		t.Fatal("secure key queued")
	}
	keyboard.SetSecureInputActive(false)
	queue.DeliverSignal("", "", &dbus.Signal{Path: managerPath, Name: monitorInterface + ".KeyEvent"})
	if (<-queue.signals).generation != 2 {
		t.Fatal("secure generation not advanced")
	}
}

func TestKeyboardConfigurationValidation(t *testing.T) {
	keyboard := New([]string{"Insert"}, input.DesktopKeyboardLayout, nil)
	if err := keyboard.SetKeyboardConfiguration(context.Background(), input.LaptopKeyboardLayout, []string{"Caps_Lock"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := keyboard.SetKeyboardConfiguration(context.Background(), input.DesktopKeyboardLayout, []string{"Super_L"}, nil); err == nil {
		t.Fatal("unsupported modifier accepted")
	}
	if keyboard.configuration.layout != input.LaptopKeyboardLayout {
		t.Fatal("failed update changed configuration")
	}
}

func TestUnknownModifierBitsDoNotDispatchTruncatedChord(t *testing.T) {
	owner := test_owner(t, input.DesktopKeyboardLayout, "Insert")
	send_key(t, owner, 0xff63, 118, 0, false)
	send_key(t, owner, 'q', 24, 1<<20, false)
	if len(owner.keyboard.commands) != 0 {
		t.Fatal("wide modifier mask became Cthulhu+Q")
	}
}
