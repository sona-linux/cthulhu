// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

/*
#include "adapter_native.h"
*/
import "C"

import "time"

// Called by the existing GLib timer. Never sleep in the event callback or
// retain a separate native object; stop on focus, foreground or secure changes.
func (adapter *Adapter) refresh_entry_name() {
	pending := &adapter.entryNameRefresh
	if !pending.event.Source.ID().Valid() {
		return
	}
	if len(adapter.nativeFocus) == 0 {
		*pending = pendingEntryName{}
		return
	}
	focus := adapter.nativeFocus[len(adapter.nativeFocus)-1]
	if !pending.current(focus.id, adapter.Foreground().Epoch, adapter.secureEpoch.Load(), time.Now()) {
		*pending = pendingEntryName{}
		return
	}
	C.atspi_accessible_clear_cache_single(focus.source)
	snapshot := snapshotFromNativeWithCaret(focus.source, true, false, false, adapter.captureSound.Load(), adapter.captureTextAttributes.Load())
	if snapshot.Defunct || !snapshot.Focused || snapshot.Role != "entry" || !snapshot.Editable {
		*pending = pendingEntryName{}
		return
	}
	if snapshot.Name == "" {
		return
	}
	if !adapter.nativeFocusIs(focus.id) || !pending.current(focus.id, adapter.Foreground().Epoch, adapter.secureEpoch.Load(), time.Now()) {
		*pending = pendingEntryName{}
		return
	}
	event, secureEpoch := pending.event, pending.secureEpoch
	*pending = pendingEntryName{}
	event.Type = AccessibleNameEvent
	snapshot.ToolkitName = event.Source.ToolkitName
	snapshot.ApplicationProcess = event.Source.ApplicationProcess
	event.Source = snapshot
	adapter.enqueueSecureEvent(event, secureEpoch)
}
