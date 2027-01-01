#ifndef CTHULHU_TYPE_TEXT_H
#define CTHULHU_TYPE_TEXT_H

#include <X11/Xlib.h>

Display *cthulhu_typing_open(void);
void cthulhu_typing_close(Display *display);
// Gives each keysym its own unused keycode. Returns 0, changing nothing, when
// there are too few. Takes and releases the X11 guard.
int cthulhu_typing_map(Display *display, const unsigned int *symbols, unsigned char *codes, int count);
// Presses and releases each keycode in order. Takes and releases the X11 guard.
int cthulhu_typing_send(Display *display, const unsigned char *codes, int count);
// Clears keycodes which still hold the given keysyms. Takes and releases the
// X11 guard.
void cthulhu_typing_unmap(Display *display, const unsigned int *symbols, const unsigned char *codes, int count);

#endif
