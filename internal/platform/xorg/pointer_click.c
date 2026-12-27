// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

#include "commands_native.h"
#include <X11/extensions/XTest.h>

// A notification or another window can cover the item. Follow the windows that
// would receive input at the point and require the expected client among them.
static int point_reaches_window(Display *display, Window root, Window wanted, int x, int y) {
    Window current = root;
    for (int depth = 0; depth < 32; depth++) {
        Window child = None;
        int localX, localY;
        if (!XTranslateCoordinates(display, root, current, x, y, &localX, &localY, &child) ||
            child == None)
            return 0;
        if (child == wanted) return 1;
        current = child;
    }
    return 0;
}

static int focus_inside_window(Display *display, Window wanted) {
    Window focus;
    int revert;
    XGetInputFocus(display, &focus, &revert);
    for (int depth = 0; depth < 32 && focus > PointerRoot; depth++) {
        if (focus == wanted) return 1;
        Window root, parent, *children = NULL;
        unsigned int count;
        if (!XQueryTree(display, focus, &root, &parent, &children, &count)) return 0;
        if (children) XFree(children);
        if (focus == root) break;
        focus = parent;
    }
    return 0;
}

// Returns 1 when done, 0 when nothing was pressed, and -1 when a press was sent
// but its outcome is unknown. A zero foreground clicks where the pointer already
// is, which must still be x, y. Button 0 only moves. The pointer stays put.
int cthulhu_pointer_click(unsigned long foreground, unsigned long target, int x, int y, int button) {
    Display *display = XOpenDisplay(NULL);
    if (!display) return 0;
    Window root = DefaultRootWindow(display), queryRoot, child;
    XWindowAttributes attributes;
    int pointerX = 0, pointerY = 0, windowX, windowY;
    unsigned int mask = 0;
    int eventBase, errorBase, major, minor;
    const unsigned int buttons = Button1Mask | Button2Mask | Button3Mask;
    const int nested = target && target != foreground;
    int ok = XTestQueryExtension(display, &eventBase, &errorBase, &major, &minor) &&
        (!foreground || read_foreground(display).window == foreground);
    int moved = 0;
    if (ok) {
        cthulhu_x11_begin_read(display);
        ok = XGetWindowAttributes(display, root, &attributes) &&
            x >= 0 && x < attributes.width && y >= 0 && y < attributes.height &&
            XQueryPointer(display, root, &queryRoot, &child, &pointerX, &pointerY,
                          &windowX, &windowY, &mask) && !(mask & buttons);
        if (ok && foreground) {
            ok = (!nested || focus_inside_window(display, target)) &&
                point_reaches_window(display, root, target, x, y);
            if (ok) ok = moved = XTestFakeMotionEvent(display, -1, x, y, CurrentTime);
            XSync(display, False);
        } else if (ok) {
            ok = pointerX == x && pointerY == y;
        }
        if (cthulhu_x11_end_read(display)) ok = 0;
    }
    // Moving can itself change the active window under focus-follows-mouse.
    if (ok && foreground && button && read_foreground(display).window != foreground) ok = 0;
    int result = ok;
    if (ok && button) {
        cthulhu_x11_begin_read(display);
        int actualX, actualY;
        ok = XQueryPointer(display, root, &queryRoot, &child, &actualX, &actualY,
                          &windowX, &windowY, &mask) &&
            actualX == x && actualY == y && !(mask & buttons) &&
            (!target || (point_reaches_window(display, root, target, x, y) &&
                         (!nested || focus_inside_window(display, target))));
        int pressed = ok && XTestFakeButtonEvent(display, button, True, CurrentTime);
        XSync(display, False);
        int released = pressed && XTestFakeButtonEvent(display, button, False, CurrentTime);
        XSync(display, False);
        int nativeError = cthulhu_x11_end_read(display);
        result = !pressed ? 0 : released && !nativeError ? 1 : -1;
    }
    if (result == 0 && moved) {
        cthulhu_x11_begin_read(display);
        int actualX, actualY;
        if (XQueryPointer(display, root, &queryRoot, &child, &actualX, &actualY,
                          &windowX, &windowY, &mask) && actualX == x && actualY == y)
            XTestFakeMotionEvent(display, -1, pointerX, pointerY, CurrentTime);
        cthulhu_x11_end_read(display);
    }
    XCloseDisplay(display);
    return result;
}
