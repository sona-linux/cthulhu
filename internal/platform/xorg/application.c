// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
#include "commands_native.h"
#include <X11/Xutil.h>
#include <string.h>
// Match identifiers, never a title substring.
int cthulhu_application_matches_unchecked(Display *display, Window window,
                                          const char *application) {
    if (!window || !application || !*application)
        return 0;
    XClassHint hint = {0};
    int ok = XGetClassHint(display, window, &hint) &&
             ((hint.res_name && !strcmp(hint.res_name, application)) ||
              (hint.res_class && !strcmp(hint.res_class, application)));
    Window focus;
    int revert;
    XGetInputFocus(display, &focus, &revert);
    int focused = 0;
    for (int i = 0; i < 64 && focus && focus != PointerRoot; i++) {
        if (focus == window) {
            focused = 1;
            break;
        }
        Window root, parent, *children = NULL;
        unsigned count;
        if (!XQueryTree(display, focus, &root, &parent, &children, &count))
            break;
        if (children)
            XFree(children);
        if (parent == focus)
            break;
        focus = parent;
    }
    if (hint.res_name)
        XFree(hint.res_name);
    if (hint.res_class)
        XFree(hint.res_class);
    return ok && focused;
}

int cthulhu_application_matches(Display *display, Window window, const char *application) {
    cthulhu_x11_begin_read(display);
    int ok = cthulhu_application_matches_unchecked(display, window, application);
    return !cthulhu_x11_end_read(display) && ok;
}

unsigned long cthulhu_application_window(const char *application) {
    Display *display = XOpenDisplay(NULL);
    if (!display)
        return 0;
    Foreground fg = read_foreground(display);
    unsigned long result =
        fg.known && cthulhu_application_matches(display, fg.window, application) ? fg.window : 0;
    XCloseDisplay(display);
    return result;
}

Foreground cthulhu_application_foreground(const char *application) {
    Foreground result = {0};
    Display *display = XOpenDisplay(NULL);
    if (!display)
        return result;
    Foreground fg = read_foreground(display);
    if (fg.known && cthulhu_application_matches(display, fg.window, application))
        result = fg;
    XCloseDisplay(display);
    return result;
}
