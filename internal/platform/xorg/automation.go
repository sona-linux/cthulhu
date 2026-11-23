// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package xorg

/*
#include "automation_native.h"
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"errors"
	"image"
	"time"
	"unsafe"

	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

func (listener *CommandListener) AutomationAction(ctx context.Context, window uint64, application string, bounds image.Rectangle, a tentaclewire.AutomationAction) error {
	if !tentaclewire.ValidAutomation(tentaclewire.Automation{Actions: []tentaclewire.AutomationAction{a}}) {
		return errors.New("invalid automation action")
	}
	op := map[string]int{"move": 1, "click": 2, "drag": 3, "scroll": 4, "tone": 5}[a.Kind]
	if op == 0 {
		return errors.New("unsupported native action")
	}
	return listener.automationNative(ctx, window, application, bounds, op, a.X, a.Y, a.Button, map[string]int{"shift": 1, "control": 4}[a.Modifier], a.Steps, a.Milliseconds)
}

func (listener *CommandListener) MoveAutomationPointer(ctx context.Context, window uint64, application string, bounds image.Rectangle, point image.Point) error {
	return listener.automationNative(ctx, window, application, bounds, 6, point.X, point.Y, 0, 0, 0, 0)
}

func (listener *CommandListener) automationNative(ctx context.Context, window uint64, application string, bounds image.Rectangle, op, x, y, button, modifier, steps, milliseconds int) error {
	if !tentaclewire.ValidApplication(application) || window == 0 || bounds.Empty() {
		return errors.New("invalid application")
	}
	name := C.CString(application)
	defer C.free(unsafe.Pointer(name))
	listener.secureMutex.Lock()
	if ctx.Err() != nil || listener.secure.Load() || listener.ocrApplied.Load() {
		listener.secureMutex.Unlock()
		return errors.New("automation input unavailable")
	}
	device := C.cthulhu_automation_begin(C.ulong(window), name, C.int(op), C.int(bounds.Min.X), C.int(bounds.Min.Y), C.int(bounds.Dx()), C.int(bounds.Dy()))
	listener.secureMutex.Unlock()
	if device == nil {
		return errors.New("automation source changed or physical input is held")
	}
	defer func() { listener.secureMutex.Lock(); C.cthulhu_automation_end(device); listener.secureMutex.Unlock() }()
	step := func(operation, x, y, button, modifier int) error {
		listener.secureMutex.Lock()
		defer listener.secureMutex.Unlock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if listener.secure.Load() || listener.ocrApplied.Load() {
			return errors.New("automation input unavailable")
		}
		if C.cthulhu_automation_step(device, C.int(operation), C.int(x), C.int(y), C.int(button), C.int(modifier)) == 0 {
			return errors.New("automation source changed or physical input is held")
		}
		return nil
	}
	switch op {
	case 1, 5, 6:
		return step(op, x, y, 0, 0)
	case 2:
		if err := step(2, 0, 0, button, modifier); err != nil {
			return err
		}
		return automationWait(ctx, time.Duration(milliseconds)*time.Millisecond)
	case 3:
		if err := step(2, 0, 0, 1, 0); err != nil {
			return err
		}
		if err := automationWait(ctx, time.Duration(milliseconds)*time.Millisecond); err != nil {
			return err
		}
		if err := step(1, x, y, 0, 0); err != nil {
			return err
		}
		return automationWait(ctx, time.Duration(milliseconds)*time.Millisecond)
	case 4:
		wheel := 4
		if steps < 0 {
			steps = -steps
			wheel = 5
		}
		for i := 0; i < steps; i++ {
			if err := step(4, 0, 0, wheel, 0); err != nil {
				return err
			}
			if i+1 < steps {
				if err := automationWait(ctx, time.Duration(milliseconds)*time.Millisecond); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return errors.New("unsupported native action")
}

// AutomationTimestamp fences XRecord observations from before a new OCR scan.
func (listener *CommandListener) AutomationTimestamp(ctx context.Context, window uint64, application string) (uint32, error) {
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if !tentaclewire.ValidApplication(application) || window == 0 || listener.secure.Load() {
		return 0, errors.New("application unavailable")
	}
	name := C.CString(application)
	defer C.free(unsafe.Pointer(name))
	timestamp := uint32(C.cthulhu_automation_time(C.ulong(window), name))
	if timestamp == 0 {
		return 0, errors.New("OCR scan timestamp unavailable")
	}
	return timestamp, nil
}

func automationWait(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
