// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

/*
#include "commands_native.h"
#include <X11/Xlib.h>
#include <X11/Xatom.h>
#include <stdlib.h>
#include <string.h>

static unsigned char *i3_property(Display *d, Window w, const char *name, Atom wanted, int bits) {
    Atom type; int format; unsigned long count, remaining;
    unsigned char *value = NULL;
    if (XGetWindowProperty(d, w, XInternAtom(d, name, False), 0, 1024, False,
            wanted, &type, &format, &count, &remaining, &value) != Success ||
            type != wanted || format != bits || remaining || !count) {
        if (value) XFree(value);
        return NULL;
    }
    return value;
}

static char *i3_socket(void) {
    Display *d = XOpenDisplay(NULL);
    if (!d) return NULL;
    cthulhu_x11_begin_read(d);
    char *socket = NULL;
    Window root = DefaultRootWindow(d);
    unsigned char *check = i3_property(d, root, "_NET_SUPPORTING_WM_CHECK", XA_WINDOW, 32);
    if (check) {
        Window wm = *(unsigned long *)check;
        XFree(check);
        unsigned char *self = i3_property(d, wm, "_NET_SUPPORTING_WM_CHECK", XA_WINDOW, 32);
        unsigned char *name = i3_property(d, wm, "_NET_WM_NAME", XInternAtom(d, "UTF8_STRING", False), 8);
        if (self && *(unsigned long *)self == wm && name && !strcmp((char *)name, "i3")) {
            unsigned char *path = i3_property(d, root, "I3_SOCKET_PATH", XInternAtom(d, "UTF8_STRING", False), 8);
            if (path) { socket = strdup((char *)path); XFree(path); }
        }
        if (self) XFree(self);
        if (name) XFree(name);
    }
    if (cthulhu_x11_end_read(d)) { free(socket); socket = NULL; }
    XCloseDisplay(d);
    return socket;
}
*/
import "C"

import (
	"os"
	"unsafe"
)

// I3Socket verifies the active X11 WM's self-referencing EWMH identity and
// reads its root socket property. An installed executable or stale I3SOCK
// alone cannot enable this backend. Called only by the desktop worker.
func I3Socket() string {
	if os.Getenv("DISPLAY") == "" {
		return ""
	}
	path := C.i3_socket()
	if path == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(path))
	return C.GoString(path)
}
