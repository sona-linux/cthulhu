// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

/*
#include "adapter_native.h"
*/
import "C"

import (
	"runtime/cgo"
	"unsafe"
)

func (adapter *Adapter) Foreground() ForegroundState {
	state := adapter.foreground.Load()
	if state == nil {
		return ForegroundState{}
	}
	return *state
}
func (adapter *Adapter) ForegroundChanges() <-chan struct{} { return adapter.foregroundChanges }
func (adapter *Adapter) refreshForeground() {
	value := adapter.foregroundReader.Read()
	previous := adapter.Foreground()
	if value == previous.Client {
		return
	}
	state := ForegroundState{Client: value, Epoch: previous.Epoch}
	if value.Window != previous.Client.Window || value.PID != previous.Client.PID || value.Known != previous.Client.Known {
		clear(adapter.foregroundProcesses)
		clear(adapter.foregroundPublishers)
	}
	if value.Known != previous.Client.Known || value.Window != previous.Client.Window {
		state.Epoch++
		adapter.foregroundWindow = ObjectID{}
		adapter.selectedTabWindow = ObjectID{}
		adapter.activeDocument = ObjectID{}
		adapter.foregroundRecovery = 8
	}
	adapter.foreground.Store(&state)
	select {
	case adapter.foregroundChanges <- struct{}{}:
	default:
	}
}

//export cthulhuAtspiForegroundCallback
func cthulhuAtspiForegroundCallback(data unsafe.Pointer) {
	handle := cgo.Handle(C.cthulhu_callback_value((*C.cthulhu_callback_data)(data)))
	adapter := handle.Value().(*Adapter)
	adapter.applySecureReset()
	if adapter.secure.Load() {
		return
	}
	adapter.refreshForeground()
	adapter.refreshWindowTitle()
	if adapter.secureResync.Swap(false) {
		adapter.foregroundRecovery = 8
	}
	adapter.recoverForeground()
	adapter.refreshEntryName()
}

func (adapter *Adapter) matchesForeground(source, window *C.AtspiAccessible, id ObjectID) bool {
	return adapter.matchForeground(source, window, id, nil, false)
}

func (adapter *Adapter) matchForeground(source, window *C.AtspiAccessible, id ObjectID, check *ForegroundCheck, focusedMenuItem bool) bool {
	state := adapter.Foreground().Client
	if !state.Known {
		return true
	}
	if window == nil {
		if check != nil {
			check.Reason = "no X11 foreground window or accessible window"
		}
		return false
	}
	pid := int(C.atspi_accessible_get_process_id(window, nil))
	if check != nil {
		check.AccessiblePID = pid
	}
	pid, nested := adapter.foregroundWindowCorrelation(window, pid)
	// Desktop panel menus can grab the keyboard while X11 still names the
	// previous application. Orca accepts their active, showing menu window.
	// Keep the correlated X11 owner so dismissal can return to that client.
	if adapter.isPanelMenu(source, window) {
		return true
	}
	if state.Window == 0 {
		if check != nil {
			check.Reason = "no X11 foreground window or accessible window"
		}
		return false
	}
	if adapter.foregroundWindow.Valid() && !nested {
		if adapter.foregroundWindow == id {
			// A Wine publisher must still identify the foreground client if
			// its previously correlated frame loses its X11 attributes.
			return pid == state.PID || !adapter.matchesWinePublisher("/proc", pid)
		}
		// Panel menus must pass the fresh popup/attached-menu checks above.
		// A delayed focused-item signal from a closed menu must not borrow
		// another panel's same-process foreground ownership.
		if adapter.applicationProcess(window) == "mate-panel" {
			focusedMenuItem = false
		}
		menuContext := focusedMenuItem || C.cthulhu_active_menu_window(window) != 0
		menuPID := adapter.wineMenuPopupProcessID("/proc", pid, id, menuContext)
		matched := foregroundMenuPopupMatches(state, adapter.foregroundWindow, id, menuPID, menuContext)
		if matched {
			return true
		}
	}
	// Same-process maximized windows can have identical bounds. As in
	// Python canBeActiveWindow(clearCache=True), only correlate a freshly
	// active, showing, non-iconified candidate. Never latch the first sibling
	// merely because its geometry matches the X11 client.
	C.atspi_accessible_clear_cache_single(window)
	states := C.atspi_accessible_get_state_set(window)
	if states == nil {
		if check != nil {
			check.Reason = "accessible window state unavailable"
		}
		return false
	}
	active := C.atspi_state_set_contains(states, C.ATSPI_STATE_ACTIVE) != 0
	showing := C.atspi_state_set_contains(states, C.ATSPI_STATE_SHOWING) != 0
	iconified := C.atspi_state_set_contains(states, C.ATSPI_STATE_ICONIFIED) != 0
	C.g_object_unref(C.gpointer(states))
	if check != nil {
		check.Active, check.Showing, check.Iconified = active, showing, iconified
	}
	if !active || !showing || iconified {
		if check != nil {
			check.Reason = "accessible window inactive, hidden, or iconified"
		}
		return false
	}
	// Tiling window managers can report GTK's frame and X11's client at
	// different origins and sizes. Our own active preferences child is known
	// by its launched PID; require X11 to confirm that process is foreground.
	if preferencesForegroundMatches(state, pid, adapter.preferencesPID.Load()) {
		adapter.foregroundWindow = id
		return true
	}
	rectangle, ok := accessibleScreenExtents(window)
	if !ok {
		if check != nil {
			check.Reason = "accessible window bounds unavailable"
		}
		return false
	}
	if !rectangle.Valid() && !nested {
		// The frame itself is unbounded; its root child may carry the
		// window-local bounds foregroundBounds can correlate instead.
		if child, childOK := rootChildScreenExtents(window); childOK {
			rectangle = foregroundBounds(rectangle, child)
		}
	}
	if check != nil {
		check.Bounds = rectangle
	}
	if nested {
		// Wine marks one window in a virtual desktop as foreground; the
		// active state above selected it. Its bounds lie within the desktop.
		if !nestedWindowMatches(state, rectangle) {
			if check != nil {
				check.Reason = "window outside the Wine virtual desktop"
			}
			return false
		}
		if adapter.foregroundWindow == id {
			return true
		}
	} else if !foregroundWindowMatches(state, pid, rectangle) {
		if check != nil {
			if state.PID > 0 && pid > 0 && state.PID != pid {
				check.Reason = "process ID differs"
			} else {
				check.Reason = "window bounds differ"
			}
		}
		return false
	}
	// Mozilla can replace its GTK application root with a Gecko root without
	// changing the X11 client. Only inspect its window list after fresh state
	// and geometry match. Existing siblings cannot retire the previous owner.
	// Windows inside one Wine virtual desktop share its X11 client: a dialog
	// or another program there takes over by becoming Wine's foreground
	// window, which the fresh active state above has confirmed.
	if adapter.foregroundWindow.Valid() && !nested && !adapter.replacesForegroundWindow(window, id, state.PID, pid) {
		if check != nil {
			check.Reason = "different accessible window from correlated foreground"
		}
		return false
	}
	if adapter.foregroundWindow.Valid() {
		adapter.forgetNativeWindowFocus(adapter.foregroundWindow)
		adapter.forgetWindowDocuments(adapter.foregroundWindow)
	}
	adapter.foregroundWindow = id
	return true
}

// accessibleScreenExtents reports the accessible's Component extents in
// screen coordinates. The returned rectangle may still be invalid (for
// example all -1) when the toolkit publishes no real bounds; ok only
// reports whether the query itself succeeded.
func accessibleScreenExtents(accessible *C.AtspiAccessible) (Rectangle, bool) {
	component := C.atspi_accessible_get_component_iface(accessible)
	if component == nil {
		return Rectangle{}, false
	}
	bounds := C.atspi_component_get_extents(component, C.ATSPI_COORD_TYPE_SCREEN, nil)
	C.g_object_unref(C.gpointer(component))
	if bounds == nil {
		return Rectangle{}, false
	}
	rectangle := Rectangle{X: int32(bounds.x), Y: int32(bounds.y), Width: int32(bounds.width), Height: int32(bounds.height)}
	C.g_free(C.gpointer(bounds))
	return rectangle, true
}

// rootChildScreenExtents reports the screen extents of the accessible's
// first child, for frames whose own bounds are unavailable.
func rootChildScreenExtents(window *C.AtspiAccessible) (Rectangle, bool) {
	child := C.atspi_accessible_get_child_at_index(window, 0, nil)
	if child == nil {
		return Rectangle{}, false
	}
	defer C.g_object_unref(C.gpointer(child))
	return accessibleScreenExtents(child)
}

// The exception is for a native menu from the panel process, never an
// arbitrary panel control or a provider claiming the panel's accessible name.
// Query fresh window state on the GLib owner; no popup state is retained.
func (adapter *Adapter) isPanelMenu(source, window *C.AtspiAccessible) bool {
	if adapter.applicationProcess(window) != "mate-panel" {
		return false
	}
	C.atspi_accessible_clear_cache_single(window)
	if C.cthulhu_active_menu_window(window) != 0 {
		return true
	}
	return adapter.applicationProcess(source) == "mate-panel" && C.cthulhu_showing_attached_menu(source, window) != 0
}

func (adapter *Adapter) replacesForegroundWindow(window *C.AtspiAccessible, id ObjectID, foregroundPID, pid int) bool {
	if foregroundPID <= 0 || pid != foregroundPID || id.BusName != adapter.foregroundWindow.BusName {
		return false
	}
	application := C.atspi_accessible_get_parent(window, nil)
	if application == nil {
		return false
	}
	defer C.g_object_unref(C.gpointer(application))
	if C.atspi_accessible_get_role(application, nil) != C.ATSPI_ROLE_APPLICATION {
		return false
	}
	// A retired GTK bridge can still answer queries after Gecko registers
	// its replacement application. Do not let that detached root reclaim
	// the client. GetApplication itself can use libatspi's old root cache.
	desktop := C.atspi_get_desktop(0)
	if desktop == nil {
		return false
	}
	defer C.g_object_unref(C.gpointer(desktop))
	C.atspi_accessible_clear_cache_single(desktop)
	var queryError *C.GError
	applications := int(C.atspi_accessible_get_child_count(desktop, &queryError))
	if queryError != nil {
		C.g_error_free(queryError)
		return false
	}
	if applications <= 0 || applications > 128 {
		return false
	}
	registered := false
	for index := 0; index < applications; index++ {
		child := C.atspi_accessible_get_child_at_index(desktop, C.gint(index), &queryError)
		if queryError != nil {
			C.g_error_free(queryError)
		}
		if child == nil {
			return false
		}
		matches := nativeObjectID(child) == nativeObjectID(application)
		C.g_object_unref(C.gpointer(child))
		if queryError != nil {
			return false
		}
		if matches {
			registered = true
			break
		}
	}
	if !registered {
		return false
	}
	C.atspi_accessible_clear_cache_single(application)
	count := int(C.atspi_accessible_get_child_count(application, &queryError))
	if queryError != nil {
		C.g_error_free(queryError)
		return false
	}
	if count <= 0 || count > 128 {
		return false
	}
	windows := make([]ObjectID, 0, count)
	for index := 0; index < count; index++ {
		child := C.atspi_accessible_get_child_at_index(application, C.gint(index), &queryError)
		if queryError != nil {
			C.g_error_free(queryError)
		}
		if child == nil {
			return false
		}
		childID := nativeObjectID(child)
		C.g_object_unref(C.gpointer(child))
		if queryError != nil || !childID.Valid() {
			return false
		}
		windows = append(windows, childID)
	}
	return foregroundWindowReplaced(adapter.foregroundWindow, id, windows)
}

// Recovery runs only at foreground transitions, off the event consumer. It
// handles returning from an empty workspace when a toolkit retains focus and
// emits no new focused-child event. Searches and retries are bounded. Only an
// event which announces focus makes it unnecessary: a tab name changing in the
// background can identify the window too, but says nothing about focus.
func (adapter *Adapter) recoverForeground() {
	secureEpoch := adapter.secureEpoch.Load()
	state := adapter.Foreground()
	if adapter.foregroundRecovery == 0 || adapter.recoveringForeground || !state.Client.Known || state.Client.Window == 0 || state.Client.PID <= 0 {
		return
	}
	adapter.foregroundRecovery--
	adapter.recoveringForeground = true
	defer func() { adapter.recoveringForeground = false }()
	desktop := C.atspi_get_desktop(0)
	if desktop == nil {
		return
	}
	defer C.g_object_unref(C.gpointer(desktop))
	count := min(int(C.atspi_accessible_get_child_count(desktop, nil)), 128)
	for i := 0; i < count; i++ {
		application := C.atspi_accessible_get_child_at_index(desktop, C.gint(i), nil)
		if application == nil {
			continue
		}
		pid := int(C.atspi_accessible_get_process_id(application, nil))
		// Skip unrelated applications before fetching their frames over D-Bus.
		// A Wine publisher passes here on process identity alone; each frame
		// below must still identify the foreground X11 client.
		if adapter.foregroundProcessID(pid) != state.Client.PID && !adapter.matchesWinePublisher("/proc", pid) {
			C.g_object_unref(C.gpointer(application))
			continue
		}
		windows := min(int(C.atspi_accessible_get_child_count(application, nil)), 128)
		for j := 0; j < windows; j++ {
			window := C.atspi_accessible_get_child_at_index(application, C.gint(j), nil)
			if window == nil {
				continue
			}
			mappedPID, _ := adapter.foregroundWindowCorrelation(window, pid)
			if mappedPID != state.Client.PID {
				C.g_object_unref(C.gpointer(window))
				continue
			}
			if state.Epoch == adapter.Foreground().Epoch && adapter.matchesForeground(window, window, nativeObjectID(window)) {
				adapter.foregroundRecovery = 0
				target := adapter.libreOfficeFrameTarget(window)
				officeFrame := target != nil
				if target == nil {
					target = C.cthulhu_focused_descendant(window)
				}
				if target == nil {
					target = (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(window)))
				}
				// Recover the active child just as a normal focus event does.
				role := C.atspi_accessible_get_role(target, nil)
				var child *C.AtspiAccessible
				if role == C.ATSPI_ROLE_TABLE {
					child = C.cthulhu_table_selected_child(target)
				}
				if role == C.ATSPI_ROLE_MENU {
					child = C.cthulhu_selected_child(target)
				}
				if child != nil {
					C.g_object_unref(C.gpointer(target))
					target = child
				}
				snapshot := snapshotFromNativeWithCaret(target, true, false, false, adapter.captureSound.Load(), adapter.captureTextAttributes.Load())
				if officeFrame {
					snapshot.ApplicationProcess = adapter.applicationProcess(target)
				}
				event := NewEvent(WindowActivatedEvent, snapshot)
				event.Window = nativeObjectID(window)
				name := C.atspi_accessible_get_name(window, nil)
				event.WindowTitle = sanitizeSnapshotField(C.GoString(name))
				C.g_free(C.gpointer(name))
				event.WindowDescription = nativeWindowDescription(window, event.Type, snapshot.Role)
				if snapshot.Role == "tree table" || snapshot.Role == "table cell" {
					if labels := C.cthulhu_collect_simple_prompt_text(window); labels != nil {
						event.WindowMessage = sanitizeSnapshotField(C.GoString(labels))
						C.g_free(C.gpointer(labels))
					}
					if event.WindowMessage == "" {
						adapter.promptRefreshWindow = event.Window
					}
				}
				event.OriginPath = event.Window.Path
				event.Foreground = adapter.Foreground()
				adapter.rememberNativeFocus(target, snapshot.ID())
				C.g_object_unref(C.gpointer(target))
				adapter.enqueueSecureEvent(event, secureEpoch)
				C.g_object_unref(C.gpointer(window))
				C.g_object_unref(C.gpointer(application))
				return
			}
			C.g_object_unref(C.gpointer(window))
		}
		C.g_object_unref(C.gpointer(application))
	}
}

// SetSecureInputActive publishes policy to the GLib owner. Native references
// are released there; no caller outside that thread touches AT-SPI objects.
