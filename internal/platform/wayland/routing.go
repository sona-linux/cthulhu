// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package wayland

/*
#cgo pkg-config: xkbcommon
#include <xkbcommon/xkbcommon.h>
*/
import "C"

import (
	"errors"
	"fmt"
	"sort"
	"time"
	"unsafe"

	"git.stormux.org/storm/cthulhu/internal/input"
)

type keyGrab struct{ Symbol, Modifiers uint32 }
type keyboardPolicy struct{ enabled, browse, button, secure, learn bool }

func modifier_symbols(names []string) ([]uint32, error) {
	var symbols []uint32
	for _, name := range names {
		switch name {
		case "Insert":
			symbols = append(symbols, 0xff63)
		case "KP_Insert":
			symbols = append(symbols, 0xff9e, 0xffb0) // NumLock alias.
		case "Caps_Lock":
			symbols = append(symbols, 0xffe5)
		default:
			return nil, fmt.Errorf("command modifier %q is unsupported; use Insert, KP_Insert, or Caps_Lock", name)
		}
	}
	return symbols, nil
}

func key_name(symbol uint32) string {
	var buffer [128]C.char
	length := C.xkb_keysym_get_name(C.xkb_keysym_t(symbol), &buffer[0], C.size_t(len(buffer)))
	if length <= 0 || int(length) >= len(buffer) {
		return ""
	}
	return C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
}

func lower_symbol(symbol uint32) uint32 { return uint32(C.xkb_keysym_to_lower(C.xkb_keysym_t(symbol))) }

// KeyboardMonitor sends keysyms rather than a keymap. Letter case is defined
// by XKB; punctuation's physical Shift pairing cannot be inferred from it.
func shifted_symbol(symbol uint32) uint32 {
	return uint32(C.xkb_keysym_to_upper(C.xkb_keysym_t(symbol)))
}

func normalize_symbol(symbol uint32) uint32 {
	symbol = lower_symbol(symbol)
	if symbol == 0xfe20 {
		return 0xff09
	} // ISO_Left_Tab.
	return symbol
}

func make_grabs(configuration keyboardConfiguration, policy keyboardPolicy) ([]uint32, []keyGrab, input.CommandBindings) {
	bindings, _ := input.ResolveCommandBindings(configuration.layout, policy.browse, configuration.bindings)
	if policy.button {
		for chord, command := range bindings {
			if command == input.DocumentActivate && !chord.CthulhuModifier {
				delete(bindings, chord)
			}
		}
	}
	if !policy.enabled || policy.secure {
		return []uint32{}, []keyGrab{}, bindings
	}
	symbols, _ := modifier_symbols(configuration.modifiers)
	unique := make(map[keyGrab]bool)
	for chord := range bindings {
		if chord.CthulhuModifier {
			continue
		}
		for _, locks := range []uint32{0, 2, 16, 18} {
			mask := uint32(chord.Modifiers) | locks
			unique[keyGrab{chord.Symbol, mask}] = true
			// Implementations differ in whether a shifted/capitalized keysym is
			// emitted; both forms resolve to the same semantic command.
			if mask&3 != 0 {
				unique[keyGrab{shifted_symbol(chord.Symbol), mask}] = true
			}
		}
	}
	grabs := make([]keyGrab, 0, len(unique))
	for grab := range unique {
		grabs = append(grabs, grab)
	}
	sort.Slice(grabs, func(i, j int) bool {
		if grabs[i].Symbol == grabs[j].Symbol {
			return grabs[i].Modifiers < grabs[j].Modifiers
		}
		return grabs[i].Symbol < grabs[j].Symbol
	})
	return symbols, grabs, bindings
}

type keyEvent struct {
	released                 bool
	state, symbol, character uint32
	code                     uint16
}

func (owner *keyboardOwner) handle_key(key keyEvent) error {
	keyboard := owner.keyboard
	keyboard.secureMutex.Lock()
	defer keyboard.secureMutex.Unlock()
	if keyboard.secure.Load() || owner.policy.secure {
		return nil
	}
	// A fresh signal can win the select before the policy wakeup. Reset at
	// delivery as well so it cannot inherit a modifier from before locking.
	owner.retire_secure_generation()
	owner.sequence = max(owner.sequence+1, uint32(time.Since(owner.started).Milliseconds())+1)
	timestamp := owner.sequence // One local clock shared by monitoring and commands.
	symbol := normalize_symbol(key.symbol)
	if key.symbol == 0xffb0 && owner.router.IsModifier(0xff9e) {
		symbol = 0xff9e
	}
	previous, repeated := owner.held[key.code]
	if previous != 0 {
		symbol = previous
	} // Releases may arrive after Shift/locks change.
	if key.released {
		delete(owner.held, key.code)
	} else {
		owner.held[key.code] = symbol
	}
	chord := owner.router.Chord(symbol, uint16(key.state))
	consumed, command := false, input.Command("")
	if owner.policy.enabled && (key.released || key.state <= 0xffff) {
		consumed, command = owner.router.Handle(symbol, key.code, uint16(key.state), !key.released)
	}
	if key.released {
		delete(owner.captured, key.code)
	} else if consumed || owner.learning {
		owner.captured[key.code] = true
	}
	keyboard.active.Store(len(owner.captured) != 0 || owner.learning)
	if !key.released && !repeated && owner.learning {
		command = input.LearnKey
		switch {
		case symbol == 0xff1b || owner.bindings[chord] == input.ToggleLearnMode:
			command = input.ToggleLearnMode
		case symbol == 0xffbe && chord.Modifiers == 0 && !chord.CthulhuModifier:
			command = input.LearnDocumentation
		case symbol == 0xffbf && chord.Modifiers == 0 && !chord.CthulhuModifier:
			command = input.LearnDefaultShortcuts
		case symbol == 0xffc0 && chord.Modifiers == 0 && !chord.CthulhuModifier:
			command = input.LearnApplicationShortcuts
		}
		if command != input.LearnKey {
			owner.learning = false
			keyboard.learn.Store(false)
		}
	} else if command == input.ToggleLearnMode {
		owner.learning = true
		keyboard.learn.Store(true)
		keyboard.learnEcho.Store(true)
	}
	if command != "" && !repeated {
		event := input.CommandEvent{Command: command, Timestamp: timestamp, Chord: chord, KeyName: key_name(symbol), LearnModeStarted: command == input.ToggleLearnMode && owner.learning}
		select {
		case keyboard.commands <- event:
		default:
			return errors.New("Wayland command queue overflow")
		}
	}
	// Command presses must not race their own speech through the independent
	// monitoring worker. Modifier observation still tracks normal input intent.
	if !consumed && !owner.policy.learn && command == "" && key.code <= 255 {
		event := input.NewKeyEvent(uint8(key.code), !key.released, key_name(key.symbol))
		event.Timestamp, event.Repeat = timestamp, !key.released && repeated
		keyboard.intent.Observe(event)
		select {
		case keyboard.events <- event:
		default:
			keyboard.overflow.Add(1)
		}
	} else if !consumed && key.code > 255 {
		keyboard.overflow.Add(1)
	}
	return nil
}
