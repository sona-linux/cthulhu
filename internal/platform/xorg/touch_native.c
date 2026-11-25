// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

// X11 helpers for touch screen support. Touch input itself is read from the
// Linux input layer; X11 only finds the client under a point and performs
// activation clicks.

#include "touch_native.h"
#include "commands_native.h"
#include <X11/Xatom.h>
#include <X11/extensions/XTest.h>
#include <X11/keysym.h>
#include <stdio.h>

Display *cthulhu_window_locator_open(void) { return XOpenDisplay(NULL); }

void cthulhu_window_locator_close(Display *display) {
    if (display) XCloseDisplay(display);
}

void cthulhu_screen_size(Display *display, int *width, int *height) {
    *width = DisplayWidth(display, DefaultScreen(display));
    *height = DisplayHeight(display, DefaultScreen(display));
}

// Walk down from the root to the deepest window at the point and report the
// nearest _NET_WM_PID, falling back to XRes for the client owning the window.
int cthulhu_window_locator_pid(Display *display, int xres, int x, int y, unsigned long *window) {
    Window root = DefaultRootWindow(display);
    int pid = 0;
    Window found = None, current = root, child = None;
    Atom pidAtom = XInternAtom(display, "_NET_WM_PID", False);
    cthulhu_x11_begin_read(display);
    for (int depth = 0; depth < 32; depth++) {
        int childX, childY;
        if (!XTranslateCoordinates(display, root, current, x, y, &childX, &childY, &child) ||
            child == None) break;
        current = child;
        Atom type = None; int format = 0; unsigned long items = 0, after = 0;
        unsigned char *data = NULL;
        if (XGetWindowProperty(display, current, pidAtom, 0, 1, False, XA_CARDINAL, &type,
                               &format, &items, &after, &data) == Success &&
            data && type == XA_CARDINAL && format == 32 && items == 1) {
            pid = (int)((unsigned long *)data)[0];
            found = current;
        }
        if (data) XFree(data);
    }
    if (cthulhu_x11_end_read(display)) pid = 0;
    // The XRes helpers take the X11 guard themselves and the guard is not
    // recursive, so they must run only after it is released above.
    if (pid <= 0 && current != root && xres) {
        pid = cthulhu_xres_client_pid(display, current);
        found = current;
    }
    if (window) *window = pid > 0 ? found : None;
    return pid > 0 ? pid : 0;
}

static int cthulhu_window_title_once(Display *display, Window window, char *title, int size) {
    Atom netName = XInternAtom(display, "_NET_WM_NAME", False);
    Atom utf8 = XInternAtom(display, "UTF8_STRING", False);
    Atom type = None; int format = 0; unsigned long items = 0, after = 0;
    unsigned char *data = NULL;
    if (XGetWindowProperty(display, window, netName, 0, 256, False, utf8, &type, &format,
                           &items, &after, &data) == Success && data && type == utf8 && format == 8) {
        snprintf(title, size, "%s", (char *)data);
    }
    if (data) XFree(data);
    if (!title[0]) {
        char *name = NULL;
        if (XFetchName(display, window, &name) && name) {
            snprintf(title, size, "%s", name);
            XFree(name);
        }
    }
    return title[0] != 0;
}

// Copy a window's title into title, preferring the UTF-8 _NET_WM_NAME. An
// inner window without a title takes the nearest titled ancestor's.
int cthulhu_window_title(Display *display, unsigned long window, char *title, int size) {
    if (!window || size < 1) return 0;
    title[0] = 0;
    Window root = DefaultRootWindow(display), current = (Window)window;
    cthulhu_x11_begin_read(display);
    for (int depth = 0; depth < 16 && current != None && current != root; depth++) {
        if (cthulhu_window_title_once(display, current, title, size)) break;
        Window queryRoot, parent = None, *children = NULL;
        unsigned int count = 0;
        if (!XQueryTree(display, current, &queryRoot, &parent, &children, &count)) break;
        if (children) XFree(children);
        current = parent;
    }
    if (cthulhu_x11_end_read(display)) title[0] = 0;
    return title[0] != 0;
}

// Press and release one key, optionally with Shift, for touch desktop
// gestures such as Tab and Escape.
int cthulhu_touch_key(Display *display, unsigned long keysym, int shift) {
    int event, error, major, minor;
    if (!XTestQueryExtension(display, &event, &error, &major, &minor)) return 0;
    KeyCode code = XKeysymToKeycode(display, (KeySym)keysym);
    KeyCode shiftCode = XKeysymToKeycode(display, XK_Shift_L);
    if (!code || (shift && !shiftCode)) return 0;
    cthulhu_x11_begin_read(display);
    char keys[32];
    XQueryKeymap(display, keys);
    // Do not release a physical key or modifier the user is already holding.
    if (keys[code / 8] & (1 << (code % 8))) {
        cthulhu_x11_end_read(display);
        return 0;
    }
    KeyCode rightShift = XKeysymToKeycode(display, XK_Shift_R);
    int ownShift = shift && !(keys[shiftCode / 8] & (1 << (shiftCode % 8))) &&
        !(rightShift && (keys[rightShift / 8] & (1 << (rightShift % 8))));
    int ok = 1;
    if (ownShift) ok = XTestFakeKeyEvent(display, shiftCode, True, CurrentTime);
    if (ok) {
        int pressed = XTestFakeKeyEvent(display, code, True, CurrentTime);
        int released = XTestFakeKeyEvent(display, code, False, CurrentTime);
        ok = pressed && released;
    }
    if (ownShift) XTestFakeKeyEvent(display, shiftCode, False, CurrentTime);
    XSync(display, False);
    if (cthulhu_x11_end_read(display)) ok = 0;
    return ok;
}

// Activate by clicking at a point, then put the pointer back so mouse review
// and the user's pointer position are undisturbed.
int cthulhu_touch_click(Display *display, int x, int y, int button) {
    int event, error, major, minor;
    if (!XTestQueryExtension(display, &event, &error, &major, &minor)) return 0;
    Window root = DefaultRootWindow(display), queryRoot, child;
    int pointerX = 0, pointerY = 0, winX, winY;
    unsigned int mask;
    int width, height;
    cthulhu_screen_size(display, &width, &height);
    if (x < 0 || y < 0 || x >= width || y >= height) return 0;
    cthulhu_x11_begin_read(display);
    int known = XQueryPointer(display, root, &queryRoot, &child, &pointerX, &pointerY,
                              &winX, &winY, &mask);
    int ok = XTestFakeMotionEvent(display, -1, x, y, CurrentTime);
    XSync(display, False);
    if (ok) {
        int pressed = XTestFakeButtonEvent(display, button, True, CurrentTime);
        XSync(display, False);
        int released = XTestFakeButtonEvent(display, button, False, CurrentTime);
        ok = pressed && released;
    }
    if (known) XTestFakeMotionEvent(display, -1, pointerX, pointerY, CurrentTime);
    if (cthulhu_x11_end_read(display)) ok = 0;
    return ok;
}
