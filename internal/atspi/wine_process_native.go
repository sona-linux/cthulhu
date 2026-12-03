// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

/*
#include "adapter_native.h"
*/
import "C"

import "unsafe"

func (adapter *Adapter) foregroundWindowProcessID(window *C.AtspiAccessible, pid int) int {
	pid = adapter.foregroundProcessID(pid)
	// Reject unrelated providers using the process cache before making an
	// AT-SPI attribute query. A positive match still needs this frame's ID.
	if window == nil || !adapter.matchesWinePublisher("/proc", pid) {
		return pid
	}
	key := C.CString("wine-access-x11-window")
	defer C.free(unsafe.Pointer(key))
	value := C.cthulhu_live_attribute(window, key)
	if value == nil {
		return pid
	}
	defer C.g_free(C.gpointer(value))
	return adapter.wineForegroundProcessID("/proc", pid, C.GoString(value))
}
