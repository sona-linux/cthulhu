// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

#include "commands_native.h"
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

// Caller holds the X11 read guard. Never trust an installed executable or an
// inherited socket variable as evidence that i3 owns this display.
static Window i3_support_window(Display *d) {
    Window wm = None;
    unsigned char *check = i3_property(d, DefaultRootWindow(d), "_NET_SUPPORTING_WM_CHECK", XA_WINDOW, 32);
    if (check) {
        Window candidate = *(unsigned long *)check;
        XFree(check);
        unsigned char *self = i3_property(d, candidate, "_NET_SUPPORTING_WM_CHECK", XA_WINDOW, 32);
        unsigned char *name = i3_property(d, candidate, "_NET_WM_NAME", XInternAtom(d, "UTF8_STRING", False), 8);
        if (self && *(unsigned long *)self == candidate && name && !strcmp((char *)name, "i3"))
            wm = candidate;
        if (self) XFree(self);
        if (name) XFree(name);
    }
    return wm;
}

// Called only when EWMH explicitly reports no active client. i3 focuses its
// support window on an empty workspace. Missing metadata or some other input
// focus must preserve the previous handoff, rather than restoring grabs.
int cthulhu_i3_no_client_focus(Display *d) {
    Window wm = i3_support_window(d), focus = None;
    if (wm == None) return 0;
    int revert;
    XGetInputFocus(d, &focus, &revert);
    return focus == wm;
}

char *cthulhu_i3_socket(void) {
    Display *d = XOpenDisplay(NULL);
    if (!d) return NULL;
    cthulhu_x11_begin_read(d);
    char *socket = NULL;
    if (i3_support_window(d) != None) {
        unsigned char *path = i3_property(d, DefaultRootWindow(d), "I3_SOCKET_PATH", XInternAtom(d, "UTF8_STRING", False), 8);
        if (path) { socket = strdup((char *)path); XFree(path); }
    }
    if (cthulhu_x11_end_read(d)) { free(socket); socket = NULL; }
    XCloseDisplay(d);
    return socket;
}
