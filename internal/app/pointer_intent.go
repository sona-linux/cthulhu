// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"errors"
	"image"
	"sync"

	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
)

const maxPointerKeyPresses = 64

var errPointerInputPending = errors.New("pending pointer input")

// pointerIntent remembers whether the user moved the mouse more recently than
// they pressed any other key. Clicks then act at the pointer instead of the
// review item. Mouse review, input and command workers share it.
type pointerIntent struct {
	mutex        sync.Mutex
	moved        bool
	point        image.Point
	name         string
	routed       image.Point
	isRouted     bool
	observed     uint32
	observedKeys [256]bool
	motionTime   uint32
	// Input and commands arrive on independent channels but share X server
	// time, so a press is excused only when a pointer command has its time.
	presses, commands []pointerKey
}

type pointerKey struct {
	time uint32
	code uint8
}

func (intent *pointerIntent) reset() {
	if intent == nil {
		return
	}
	intent.mutex.Lock()
	defer intent.mutex.Unlock()
	intent.forgetLocked()
	intent.isRouted = false
	intent.observed = 0
}

func (intent *pointerIntent) forgetLocked() {
	intent.moved, intent.name, intent.presses, intent.commands = false, "", nil, nil
}

func (intent *pointerIntent) observe(event input.Event) {
	intent.mutex.Lock()
	defer intent.mutex.Unlock()
	if intent.observed != event.Timestamp {
		intent.observed, intent.observedKeys = event.Timestamp, [256]bool{}
	}
	if event.Motion {
		if intent.isRouted && intent.routed == event.Pointer {
			return
		}
		if !intent.moved || intent.point != event.Pointer {
			intent.moved, intent.point, intent.name = true, event.Pointer, ""
			intent.motionTime = event.Timestamp
			intent.presses = nil
		}
		intent.isRouted = false
		return
	}
	intent.observedKeys[event.Keycode] = true
	if !event.Pressed || event.Repeat || event.Kind == input.KeyModifier || !intent.moved {
		return
	}
	switch event.Name {
	case "Caps_Lock", "Num_Lock", "Super_L", "Super_R":
		return
	}
	if len(intent.presses) >= maxPointerKeyPresses {
		intent.forgetLocked()
		return
	}
	intent.presses = append(intent.presses, pointerKey{event.Timestamp, event.Keycode})
}

func (intent *pointerIntent) routedTo(point image.Point) bool {
	intent.mutex.Lock()
	defer intent.mutex.Unlock()
	return intent.isRouted && intent.routed == point
}

func (intent *pointerIntent) describe(point image.Point, name string) {
	if intent == nil {
		return
	}
	intent.mutex.Lock()
	defer intent.mutex.Unlock()
	if intent.moved && intent.point == point {
		intent.name = name
	}
}

func (intent *pointerIntent) route(point image.Point) {
	intent.mutex.Lock()
	defer intent.mutex.Unlock()
	intent.forgetLocked()
	intent.routed, intent.isRouted = point, true
}

func (intent *pointerIntent) expect(event input.CommandEvent) {
	intent.mutex.Lock()
	defer intent.mutex.Unlock()
	if len(intent.commands) == maxPointerKeyPresses {
		copy(intent.commands, intent.commands[1:])
		intent.commands = intent.commands[:len(intent.commands)-1]
	}
	intent.commands = append(intent.commands, pointerKey{event.Timestamp, event.Keycode})
}

// XRecord supplies motion and key edges in one stream. Let it catch up to
// the shortcut before deciding, and require the coordinates from the edge.
func (intent *pointerIntent) target(event input.CommandEvent) (name string, mouse bool, err error) {
	intent.mutex.Lock()
	defer intent.mutex.Unlock()
	delta := int32(intent.observed - event.Timestamp)
	if intent.observed == 0 || delta < 0 || (delta == 0 && !intent.observedKeys[event.Keycode]) {
		return "", false, errPointerInputPending
	}
	if !intent.moved {
		return "", false, nil
	}
	if intent.point != event.Pointer || int32(intent.motionTime-event.Timestamp) > 0 {
		// Avoid clicking either target once the user has moved past the
		// shortcut's location.
		return "", false, xorg.ErrPointerUnavailable
	}
	remaining := intent.presses[:0]
	keyboard := false
	for _, press := range intent.presses {
		if int32(press.time-event.Timestamp) > 0 {
			remaining = append(remaining, press)
			continue
		}
		excused := false
		for _, known := range intent.commands {
			excused = excused || press == known
		}
		if !excused {
			keyboard = true
		}
	}
	if keyboard {
		intent.moved, intent.name = false, ""
	}
	intent.presses = remaining
	return intent.name, !keyboard, nil
}
