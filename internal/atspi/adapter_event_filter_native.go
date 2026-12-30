// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

/*
#include "adapter_native.h"
*/
import "C"

import "git.stormux.org/storm/cthulhu/internal/webscripts"

// Reject routine background updates before resolving a selected descendant or
// capturing text, attributes, values and geometry. Global lifecycle events and
// supported notifications retain their existing handling. No new ownership is
// inferred from a background control's FOCUSED or SELECTED state.
func (adapter *Adapter) filterNativeBackgroundEvent(event *C.AtspiEvent, eventType string, origin ObjectID, webNotification bool) bool {
	switch eventType {
	case WindowCreateEvent, WindowActivatedEvent, WindowDeactivatedEvent, WindowDestroyedEvent, DefunctStateEvent:
		return false
	case AnnouncementEvent:
		// An announcement is an explicit request to speak, commonly from a
		// provider that never owns focus (for example a compositor's own
		// accessible tree). Foreground ownership must not discard it.
		return false
	}
	foreground := adapter.Foreground()
	if !foreground.Client.Known || webNotification {
		return false
	}
	if adapter.backgroundProgress.Load() && (eventType == ValueChangedEvent || eventType == AccessibleValueEvent) &&
		C.atspi_accessible_get_role(event.source, nil) == C.ATSPI_ROLE_PROGRESS_BAR {
		// The user asked to hear progress from windows without focus.
		return false
	}
	// This reads libatspi's cached role/application name only. Missing metadata
	// takes the established path so a newly published alert is not lost.
	if C.cthulhu_may_be_background_notification(event.source) != 0 {
		return false
	}
	if foreground.Client.Window == 0 &&
		adapter.applicationProcess(event.source) != "mate-panel" {
		return true
	}
	window := C.cthulhu_window_ancestor(event.source)
	if window == nil {
		// Chromium can detach its retained document while replacing the frame.
		// The existing recovery path must resolve that association.
		return false
	}
	defer C.g_object_unref(C.gpointer(window))
	// An embedded GTK applet has its own provider bus but belongs to the
	// socket host's window. Resolve that ancestry before the cross-bus fast
	// rejection; the host still has to pass normal X11 foreground checks.
	// Wine virtual desktops also allow a newly active frame to belong to
	// another publisher with the same X11 client. Check that frame below.
	windowID := nativeObjectID(window)
	if adapter.foregroundWindow.Valid() && origin.BusName != adapter.foregroundWindow.BusName &&
		windowID.BusName != adapter.foregroundWindow.BusName && adapter.applicationProcess(event.source) != "mate-panel" &&
		!adapter.matchesWinePublisher("/proc", int(C.atspi_accessible_get_process_id(window, nil))) {
		return true
	}
	focusedMenuItem := false
	if eventType == FocusEvent || eventType == FocusedStateEvent && event.detail1 != 0 {
		switch C.atspi_accessible_get_role(event.source, nil) {
		case C.ATSPI_ROLE_MENU_ITEM, C.ATSPI_ROLE_CHECK_MENU_ITEM, C.ATSPI_ROLE_RADIO_MENU_ITEM:
			focusedMenuItem = true
		}
	}
	if adapter.matchForeground(event.source, window, windowID, nil, focusedMenuItem) {
		return false
	}
	if (eventType == FocusEvent || eventType == FocusedStateEvent && event.detail1 != 0) &&
		adapter.matchSteamOverlayFocus(window) {
		return false
	}
	if origin.BusName == adapter.foregroundWindow.BusName {
		// Browser suggestions and tooltips can occupy a different top-level
		// without taking X11 focus. Preserve their existing event-loop checks;
		// a popup-for relation alone never grants presentation ownership here.
		role := C.atspi_accessible_get_role(event.source, nil)
		if eventType == ShowingStateEvent && role == C.ATSPI_ROLE_TOOL_TIP {
			return false
		}
		switch role {
		case C.ATSPI_ROLE_LIST, C.ATSPI_ROLE_LIST_BOX, C.ATSPI_ROLE_LIST_ITEM,
			C.ATSPI_ROLE_MENU, C.ATSPI_ROLE_MENU_ITEM, C.ATSPI_ROLE_PUSH_BUTTON, C.ATSPI_ROLE_TOGGLE_BUTTON:
			if popupFor := C.cthulhu_autocomplete_popup_target(event.source); popupFor != nil {
				id := nativeObjectID(popupFor)
				C.g_object_unref(C.gpointer(popupFor))
				if id.Valid() && id.BusName == origin.BusName {
					return false
				}
			}
		}
	}
	return true
}

// matchSteamOverlayFocus checks fresh frame state for a Steam overlay focus
// gain. It never changes the correlated foreground window: the main Big
// Picture frame keeps that role and reclaims focus when the overlay closes.
func (adapter *Adapter) matchSteamOverlayFocus(window *C.AtspiAccessible) bool {
	if window == nil {
		return false
	}
	process := adapter.applicationProcess(window)
	if webscripts.MatchProcess(process) != webscripts.Steam {
		return false
	}
	pid := adapter.foregroundWindowProcessID(window, int(C.atspi_accessible_get_process_id(window, nil)))
	C.atspi_accessible_clear_cache_single(window)
	states := C.atspi_accessible_get_state_set(window)
	if states == nil {
		return false
	}
	showing := C.atspi_state_set_contains(states, C.ATSPI_STATE_SHOWING) != 0
	iconified := C.atspi_state_set_contains(states, C.ATSPI_STATE_ICONIFIED) != 0
	C.g_object_unref(C.gpointer(states))
	return steamOverlayFocusMatches(adapter.Foreground().Client, process, pid, true, showing, iconified)
}

// unfocusedMenuItemState reports a state change on a menu item which never
// held focus. Only the focused object's state is presented, and the captured
// trees were already refreshed. LibreOffice updates every menu item when a
// window opens; capturing each one held back the user's own focus events for
// several seconds.
func (adapter *Adapter) unfocusedMenuItemState(event *C.AtspiEvent, eventType string, origin ObjectID) bool {
	if eventType != "object:state-changed:sensitive" && eventType != "object:state-changed:checked" {
		return false
	}
	for _, item := range adapter.nativeFocus {
		if item.id == origin {
			return false
		}
	}
	switch C.atspi_accessible_get_role(event.source, nil) {
	case C.ATSPI_ROLE_MENU_ITEM, C.ATSPI_ROLE_CHECK_MENU_ITEM, C.ATSPI_ROLE_RADIO_MENU_ITEM, C.ATSPI_ROLE_INVALID:
		return true
	}
	return false
}
