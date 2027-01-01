// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
#include "automation_native.h"
#include <X11/Xatom.h>
#include <X11/Xutil.h>
#include <X11/extensions/XTest.h>
#include <X11/keysym.h>
#include <stdlib.h>
#include <string.h>

// One bounded native operation per step. Go owns waits and cancellation;
// cleanup owns every synthetic release even after focus or lock changes.
struct CthulhuAutomation {
    Display *display;
    Foreground source;
    char application[128];
    int button;
    KeyCode modifier;
};

static int automation_idle(CthulhuAutomation *device) {
    char keys[32];
    XQueryKeymap(device->display, keys);
    if (device->modifier)
        keys[device->modifier / 8] &= ~(1U << (device->modifier % 8));
    int held = 0;
    for (int i = 0; i < 32; i++)
        held |= keys[i];
    Window root, child;
    int px, py, wx, wy;
    unsigned mask;
    if (!XQueryPointer(device->display, DefaultRootWindow(device->display), &root, &child, &px, &py,
                       &wx, &wy, &mask))
        return 0;
    unsigned owned = device->button ? (Button1Mask << (device->button - 1)) : 0;
    return !held &&
           !(mask &
             ((Button1Mask | Button2Mask | Button3Mask | Button4Mask | Button5Mask) & ~owned));
}

CthulhuAutomation *cthulhu_automation_begin(unsigned long window, const char *application,
                                            int operation, int x, int y, int width, int height) {
    Display *display = XOpenDisplay(NULL);
    if (!display)
        return NULL;
    Foreground fg = read_foreground(display);
    int base, error, major, minor;
    CthulhuAutomation *device = calloc(1, sizeof(*device));
    if (!device) {
        XCloseDisplay(display);
        return NULL;
    }
    device->display = display;
    device->source = fg;
    if (!application || strlen(application) >= sizeof(device->application) || !window ||
        !fg.known || fg.window != window || fg.width <= 0 || fg.height <= 0 || fg.x != x ||
        fg.y != y || fg.width != width || fg.height != height ||
        !cthulhu_application_matches(display, window, application) || !automation_idle(device) ||
        !XTestQueryExtension(display, &base, &error, &major, &minor))
        goto fail;
    strcpy(device->application, application);
    if (operation == 2 || operation == 3 || operation == 4) {
        Window root, child;
        int px, py, wx, wy;
        unsigned mask;
        if (!XQueryPointer(display, DefaultRootWindow(display), &root, &child, &px, &py, &wx, &wy,
                           &mask) ||
            px < fg.x || px >= fg.x + fg.width || py < fg.y || py >= fg.y + fg.height)
            goto fail;
    }
    return device;
fail:
    XCloseDisplay(display);
    free(device);
    return NULL;
}

int cthulhu_automation_step(CthulhuAutomation *device, int operation, int x, int y, int button,
                            int modifier) {
    Display *display = device->display;
    // Prevent another client changing focus/geometry between validation and effect.
    // No sleep or Go callback occurs while the X server is held.
    cthulhu_x11_begin_read(display);
    XGrabServer(display);
    Foreground source = device->source;
    XWindowAttributes attributes;
    Window child;
    int origin_x = 0, origin_y = 0;
    int ok = XGetWindowAttributes(display, source.window, &attributes) &&
             attributes.map_state == IsViewable &&
             XTranslateCoordinates(display, source.window, DefaultRootWindow(display), 0, 0,
                                   &origin_x, &origin_y, &child) &&
             origin_x == source.x && origin_y == source.y && attributes.width == source.width &&
             attributes.height == source.height &&
             cthulhu_application_matches_unchecked(display, source.window, device->application) &&
             automation_idle(device);
    if (ok && (operation == 1 || operation == 6)) {
        if (operation == 1) {
            x = source.x + (int)(((long long)source.width * x + 5000) / 10000);
            y = source.y + (int)(((long long)source.height * y + 5000) / 10000);
            if (x >= source.x + source.width)
                x = source.x + source.width - 1;
            if (y >= source.y + source.height)
                y = source.y + source.height - 1;
        }
        if (x < source.x || x >= source.x + source.width || y < source.y ||
            y >= source.y + source.height || x < 0 || y < 0 ||
            x >= DisplayWidth(display, DefaultScreen(display)) ||
            y >= DisplayHeight(display, DefaultScreen(display)))
            ok = 0;
        if (ok)
            ok = XTestFakeMotionEvent(display, -1, x, y, CurrentTime);
    } else if (ok && operation == 2) {
        KeyCode code = modifier == 1   ? XKeysymToKeycode(display, XK_Shift_L)
                       : modifier == 4 ? XKeysymToKeycode(display, XK_Control_L)
                                       : 0;
        if ((button != 1 && button != 3) || device->button || (modifier && !code))
            ok = 0;
        if (ok && code) {
            ok = XTestFakeKeyEvent(display, code, True, CurrentTime);
            if (ok)
                device->modifier = code;
        }
        if (ok) {
            ok = XTestFakeButtonEvent(display, button, True, CurrentTime);
            if (ok)
                device->button = button;
        }
    } else if (ok && operation == 4) {
        if (button != 4 && button != 5)
            ok = 0;
        if (ok) {
            int pressed = XTestFakeButtonEvent(display, button, True, CurrentTime);
            int released = XTestFakeButtonEvent(display, button, False, CurrentTime);
            ok = pressed && released;
        }
    } else if (ok && operation == 5) {
        XBell(display, 0);
    } else
        ok = 0;
    XUngrabServer(display);
    return !cthulhu_x11_end_read(display) && ok;
}

void cthulhu_automation_end(CthulhuAutomation *device) {
    if (!device)
        return;
    if (device->button)
        XTestFakeButtonEvent(device->display, device->button, False, CurrentTime);
    if (device->modifier)
        XTestFakeKeyEvent(device->display, device->modifier, False, CurrentTime);
    XSync(device->display, False);
    XCloseDisplay(device->display);
    free(device);
}

unsigned long cthulhu_automation_time(unsigned long window, const char *application) {
    Display *display = XOpenDisplay(NULL);
    if (!display)
        return 0;
    Foreground fg = read_foreground(display);
    if (fg.window != window || !cthulhu_application_matches(display, window, application)) {
        XCloseDisplay(display);
        return 0;
    }
    XSetWindowAttributes attributes = {0};
    attributes.event_mask = PropertyChangeMask;
    Window probe = XCreateWindow(display, DefaultRootWindow(display), 0, 0, 1, 1, 0, 0, InputOnly,
                                 CopyFromParent, CWEventMask, &attributes);
    unsigned char value = 0;
    XChangeProperty(display, probe, XInternAtom(display, "_CTHULHU_AUTOMATION_TIME", False),
                    XA_INTEGER, 8, PropModeReplace, &value, 1);
    XEvent event;
    XWindowEvent(display, probe, PropertyChangeMask, &event);
    unsigned long timestamp = event.xproperty.time;
    XDestroyWindow(display, probe);
    XCloseDisplay(display);
    return timestamp;
}

int cthulhu_assistant_foreground(Foreground *result, char *application, int size) {
    Display *display = XOpenDisplay(NULL);
    if (!display)
        return 0;
    Foreground fg = read_foreground(display);
    int ok = 0;
    if (fg.known && fg.window && fg.width > 0 && fg.height > 0) {
        cthulhu_x11_begin_read(display);
        XClassHint hint = {0};
        if (XGetClassHint(display, fg.window, &hint)) {
            // Prefer the class: cthulhu_application_matches accepts either.
            const char *name = hint.res_class && *hint.res_class ? hint.res_class : hint.res_name;
            if (name && *name && strlen(name) < (size_t)size) {
                strcpy(application, name);
                ok = 1;
            }
            if (hint.res_name)
                XFree(hint.res_name);
            if (hint.res_class)
                XFree(hint.res_class);
        }
        ok = !cthulhu_x11_end_read(display) && ok;
    }
    XCloseDisplay(display);
    if (ok)
        *result = fg;
    return ok;
}
