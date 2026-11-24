#ifndef CTHULHU_TOUCH_NATIVE_H
#define CTHULHU_TOUCH_NATIVE_H

#include <X11/Xlib.h>

Display *cthulhu_window_locator_open(void);
void cthulhu_window_locator_close(Display *display);
void cthulhu_screen_size(Display *display, int *width, int *height);
int cthulhu_xres_client_pids_supported(Display *display);
// Takes and releases the X11 guard; the caller must not hold it.
int cthulhu_window_locator_pid(Display *display, int xres, int x, int y, unsigned long *window);
// Takes and releases the X11 guard; the caller must not hold it.
int cthulhu_touch_click(Display *display, int x, int y, int button);
// Takes and releases the X11 guard; the caller must not hold it.
int cthulhu_touch_key(Display *display, unsigned long keysym, int shift);

// Takes and releases the X11 guard; the caller must not hold it.
int cthulhu_window_title(Display *display, unsigned long window, char *title, int size);

#endif
