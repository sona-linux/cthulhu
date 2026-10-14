package xorg

/*
#include "commands_native.h"
#include <X11/XKBlib.h>
*/
import "C"

func ActiveWindowIsXTerm() bool {
	return C.cthulhu_active_window_is_xterm() != 0
}

// Foreground is an immutable X11 client identity and its screen rectangle.
// Known with Window == 0 means no foreground client, not missing metadata.
type Foreground struct {
	Known                                   bool
	Window                                  uint64
	PID                                     int
	X, Y, Width, Height                     int
	OuterX, OuterY, OuterWidth, OuterHeight int
}

// ForegroundReader has no goroutine. Its native event-loop owner opens, reads,
// and closes it on that thread; no consumer performs X11 I/O.
type ForegroundReader struct{ display *C.Display }

func OpenForegroundReader() *ForegroundReader {
	display := C.XOpenDisplay(nil)
	if display == nil {
		return nil
	}
	return &ForegroundReader{display: display}
}
func (reader *ForegroundReader) Read() Foreground {
	if reader == nil {
		return Foreground{}
	}
	value := C.read_foreground(reader.display)
	return Foreground{Known: value.known != 0, Window: uint64(value.window), PID: int(value.pid),
		X: int(value.x), Y: int(value.y), Width: int(value.width), Height: int(value.height), OuterX: int(value.outerX), OuterY: int(value.outerY), OuterWidth: int(value.outerWidth), OuterHeight: int(value.outerHeight)}
}
func (reader *ForegroundReader) Close() {
	if reader != nil {
		C.XCloseDisplay(reader.display)
		reader.display = nil
	}
}
