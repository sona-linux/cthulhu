// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

#include "type_text.h"
#include "commands_native.h"
#include <X11/extensions/XTest.h>

Display *cthulhu_typing_open(void) {
    int event, error, major, minor;
    Display *display = XOpenDisplay(NULL);
    if (display && !XTestQueryExtension(display, &event, &error, &major, &minor)) {
        XCloseDisplay(display);
        display = NULL;
    }
    return display;
}

void cthulhu_typing_close(Display *display) { XCloseDisplay(display); }

static int holds_only(const KeySym *row, int width, KeySym symbol) {
    for (int column = 0; column < width; column++)
        if (row[column] != NoSymbol && row[column] != symbol) return 0;
    return symbol == NoSymbol || row[0] == symbol;
}

int cthulhu_typing_map(Display *display, const unsigned int *symbols, unsigned char *codes, int count) {
    int first, last, width = 0, found = 0;
    XDisplayKeycodes(display, &first, &last);
    cthulhu_x11_begin_read(display);
    KeySym *map = XGetKeyboardMapping(display, (KeyCode)first, last - first + 1, &width);
    // Search down from the top: low unused keycodes are more often real keys
    // which this keyboard layout leaves empty.
    for (int code = last; map && code >= first && found < count; code--)
        if (holds_only(map + (code - first) * width, width, NoSymbol)) codes[found++] = (unsigned char)code;
    if (map) XFree(map);
    int ok = found == count;
    for (int i = 0; ok && i < count; i++) {
        // The same symbol with and without Shift.
        KeySym pair[2] = {symbols[i], symbols[i]};
        XChangeKeyboardMapping(display, codes[i], 2, pair, 1);
    }
    XSync(display, False);
    if (cthulhu_x11_end_read(display)) ok = 0;
    return ok;
}

int cthulhu_typing_send(Display *display, const unsigned char *codes, int count) {
    int ok = 1;
    cthulhu_x11_begin_read(display);
    for (int i = 0; ok && i < count; i++) {
        int pressed = XTestFakeKeyEvent(display, codes[i], True, CurrentTime);
        int released = XTestFakeKeyEvent(display, codes[i], False, CurrentTime);
        ok = pressed && released;
    }
    XSync(display, False);
    if (cthulhu_x11_end_read(display)) ok = 0;
    return ok;
}

void cthulhu_typing_unmap(Display *display, const unsigned int *symbols, const unsigned char *codes, int count) {
    cthulhu_x11_begin_read(display);
    for (int i = 0; i < count; i++) {
        int width = 0;
        KeySym *row = XGetKeyboardMapping(display, codes[i], 1, &width);
        KeySym none = NoSymbol;
        if (row && width > 0 && holds_only(row, width, symbols[i]))
            XChangeKeyboardMapping(display, codes[i], 1, &none, 1);
        if (row) XFree(row);
    }
    XSync(display, False);
    cthulhu_x11_end_read(display);
}
