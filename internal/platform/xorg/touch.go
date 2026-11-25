// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

/*
#cgo pkg-config: x11 xtst xres
#include "touch_native.h"
*/
import "C"

// WindowLocator finds the client under a screen point and performs touch
// activation clicks on its own X connection. Use it from one goroutine and
// close it after that goroutine stops.
type WindowLocator struct {
	display *C.Display
	xres    C.int
}

func OpenWindowLocator() *WindowLocator {
	display := C.cthulhu_window_locator_open()
	if display == nil {
		return nil
	}
	return &WindowLocator{display: display, xres: C.cthulhu_xres_client_pids_supported(display)}
}

// ScreenSize reports the X screen size in pixels.
func (locator *WindowLocator) ScreenSize() (width, height int) {
	if locator == nil || locator.display == nil {
		return 0, 0
	}
	var w, h C.int
	C.cthulhu_screen_size(locator.display, &w, &h)
	return int(w), int(h)
}

// WindowAt reports the client process and window under a screen point.
func (locator *WindowLocator) WindowAt(x, y int) (pid int, window uint64) {
	if locator == nil || locator.display == nil {
		return 0, 0
	}
	var native C.ulong
	pid = int(C.cthulhu_window_locator_pid(locator.display, locator.xres, C.int(x), C.int(y), &native))
	return pid, uint64(native)
}

// WindowTitle reports a window's title, or "" when it has none.
func (locator *WindowLocator) WindowTitle(window uint64) string {
	if locator == nil || locator.display == nil || window == 0 {
		return ""
	}
	var title [512]C.char
	if C.cthulhu_window_title(locator.display, C.ulong(window), &title[0], C.int(len(title))) == 0 {
		return ""
	}
	return C.GoString(&title[0])
}

// Click presses and releases a mouse button (1 left, 3 right, 4 and 5 the
// wheel) at a point and returns the pointer to where it was.
func (locator *WindowLocator) Click(x, y, button int) bool {
	if locator == nil || locator.display == nil || button < 1 || button > 5 {
		return false
	}
	return C.cthulhu_touch_click(locator.display, C.int(x), C.int(y), C.int(button)) != 0
}

// Scroll turns the mouse wheel at a point: positive steps scroll down.
func (locator *WindowLocator) Scroll(x, y, steps int) bool {
	button := 5
	if steps < 0 {
		button, steps = 4, -steps
	}
	for range steps {
		if !locator.Click(x, y, button) {
			return false
		}
	}
	return true
}

// Touch desktop keys. Values are X keysyms.
const (
	KeyTab    = 0xff09
	KeyEscape = 0xff1b
	KeyMenu   = 0xff67
)

// Key presses and releases one key, with Shift held when shift is set.
func (locator *WindowLocator) Key(keysym uint32, shift bool) bool {
	if locator == nil || locator.display == nil {
		return false
	}
	value := C.int(0)
	if shift {
		value = 1
	}
	return C.cthulhu_touch_key(locator.display, C.ulong(keysym), value) != 0
}

func (locator *WindowLocator) Close() {
	if locator != nil && locator.display != nil {
		C.cthulhu_window_locator_close(locator.display)
		locator.display = nil
	}
}
