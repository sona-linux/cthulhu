// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package xorg

/*
#include "automation_native.h"
*/
import "C"

import (
	"context"
	"errors"
	"image"
	"time"
	"unsafe"

	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

// ErrAssistantOutside reports a pointer request outside the active window.
var ErrAssistantOutside = errors.New("point is outside the active window")

// AssistantForeground returns the X11 foreground client, its WM_CLASS and its
// client rectangle in root pixels.
func (listener *CommandListener) AssistantForeground() (uint64, string, image.Rectangle, error) {
	if listener.secure.Load() {
		return 0, "", image.Rectangle{}, errors.New("assistant input unavailable")
	}
	var fg C.Foreground
	buffer := make([]byte, 128)
	if C.cthulhu_assistant_foreground(&fg, (*C.char)(unsafe.Pointer(&buffer[0])), C.int(len(buffer))) == 0 {
		return 0, "", image.Rectangle{}, errors.New("active window unavailable")
	}
	application := C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
	if !input.ValidApplication(application) {
		return 0, "", image.Rectangle{}, errors.New("active window unavailable")
	}
	bounds := image.Rect(int(fg.x), int(fg.y), int(fg.x+fg.width), int(fg.y+fg.height))
	return uint64(fg.window), application, bounds, nil
}

// AssistantPointer performs one pointer request in the current foreground
// window. Every native step revalidates the window, its geometry and that no
// physical key or button is held, exactly like application automation.
func (listener *CommandListener) AssistantPointer(ctx context.Context, request tentaclewire.AssistantPointerRequest) error {
	if !tentaclewire.ValidAssistantPointerRequest(request) {
		return errors.New("invalid pointer request")
	}
	window, application, bounds, err := listener.AssistantForeground()
	if err != nil {
		return err
	}
	point := image.Pt(request.X, request.Y)
	if !point.In(bounds) {
		return ErrAssistantOutside
	}
	move := func() error {
		return listener.automationNative(ctx, window, application, bounds, 6, point.X, point.Y, 0, 0, 0, 0)
	}
	click := func(button int) error {
		modifier := map[string]int{"shift": 1, "control": 4}[request.Modifier]
		return listener.automationNative(ctx, window, application, bounds, 2, 0, 0, button, modifier, 0, 0)
	}
	if err := move(); err != nil {
		return err
	}
	switch request.Action {
	case "move":
		return nil
	case "click":
		return click(1)
	case "right_click":
		return click(3)
	case "double_click":
		if err := click(1); err != nil {
			return err
		}
		if err := automationWait(ctx, 60*time.Millisecond); err != nil {
			return err
		}
		return click(1)
	case "drag":
		target := image.Pt(request.ToX, request.ToY)
		if !target.In(bounds) {
			return ErrAssistantOutside
		}
		// The native drag destination is in ten-thousandths of the client.
		x := (target.X - bounds.Min.X) * 10000 / bounds.Dx()
		y := (target.Y - bounds.Min.Y) * 10000 / bounds.Dy()
		return listener.automationNative(ctx, window, application, bounds, 3, x, y, 1, 0, 0, 150)
	case "scroll":
		// Native wheel steps scroll up for positive counts.
		return listener.automationNative(ctx, window, application, bounds, 4, 0, 0, 0, 0, -request.Steps, 40)
	}
	return errors.New("unsupported pointer action")
}
