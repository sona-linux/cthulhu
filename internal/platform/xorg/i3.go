// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

/*
#include "commands_native.h"
#include <stdlib.h>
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
	path := C.cthulhu_i3_socket()
	if path == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(path))
	return C.GoString(path)
}
