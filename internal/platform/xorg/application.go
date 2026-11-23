// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package xorg

/*
#include "commands_native.h"
#include <stdlib.h>
*/
import "C"
import (
	"errors"
	"image"
	"unsafe"

	"git.stormux.org/storm/cthulhu/internal/input"
)

func (listener *CommandListener) ApplicationWindow(application string) (uint64, error) {
	if !input.ValidApplication(application) || listener.secure.Load() || !listener.ApplicationBindingsAvailable() {
		return 0, errors.New("application unavailable")
	}
	name := C.CString(application)
	defer C.free(unsafe.Pointer(name))
	window := uint64(C.cthulhu_application_window(name))
	if window == 0 {
		return 0, errors.New("application is not focused")
	}
	return window, nil
}

// ApplicationBounds captures the client rectangle for the whole command.
func (listener *CommandListener) ApplicationBounds(application string, window uint64) (image.Rectangle, error) {
	if !input.ValidApplication(application) || window == 0 || listener.secure.Load() {
		return image.Rectangle{}, errors.New("application unavailable")
	}
	name := C.CString(application)
	defer C.free(unsafe.Pointer(name))
	source := C.cthulhu_application_foreground(name)
	if uint64(source.window) != window || source.width <= 0 || source.height <= 0 {
		return image.Rectangle{}, errors.New("application source changed")
	}
	return image.Rect(int(source.x), int(source.y), int(source.x+source.width), int(source.y+source.height)), nil
}
