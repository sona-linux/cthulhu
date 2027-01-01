// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

/*
#include "adapter_native.h"
*/
import "C"

import (
	"strconv"
	"unsafe"
)

func nativeWineFrameWindow(window *C.AtspiAccessible) uint64 {
	attributes := C.atspi_accessible_get_attributes(window, nil)
	if attributes == nil {
		return 0
	}
	defer C.g_hash_table_unref(attributes)
	id, _ := strconv.ParseUint(wineX11Attribute(attributes, "wine-access-x11-window"), 10, 32)
	return id
}

func (adapter *Adapter) foregroundWindowProcessID(window *C.AtspiAccessible, pid int) int {
	mapped, nested := adapter.foregroundWindowCorrelation(window, pid)
	if nested {
		// OCR and Steam overlays require the frame's own X11 client.
		// A desktop match requires separate active-state and bounds checks.
		return pid
	}
	return mapped
}

// foregroundWindowCorrelation maps a Wine Access publisher's frame to the X11
// foreground client's process. nested reports a frame inside the foreground
// Wine virtual desktop, which callers must also require to be active.
func (adapter *Adapter) foregroundWindowCorrelation(window *C.AtspiAccessible, pid int) (mapped int, nested bool) {
	pid = adapter.foregroundProcessID(pid)
	// Reject unrelated providers using the process cache before making an
	// AT-SPI attribute query. A positive match still needs this frame's ID.
	if window == nil || !adapter.matchesWinePublisher("/proc", pid) {
		return pid, false
	}
	// Both IDs describe the same frame; read them from one attribute query.
	attributes := C.atspi_accessible_get_attributes(window, nil)
	if attributes == nil {
		return pid, false
	}
	defer C.g_hash_table_unref(attributes)
	windowID := wineX11Attribute(attributes, "wine-access-x11-window")
	desktopID := wineX11Attribute(attributes, "wine-access-x11-desktop")
	return adapter.wineFrameCorrelation("/proc", pid, windowID, desktopID)
}

func wineX11Attribute(attributes *C.GHashTable, name string) string {
	key := C.CString(name)
	defer C.free(unsafe.Pointer(key))
	value := C.g_hash_table_lookup(attributes, C.gconstpointer(unsafe.Pointer(key)))
	return C.GoString((*C.char)(value))
}
