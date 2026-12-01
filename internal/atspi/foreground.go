// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"math"
	"slices"

	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
	"git.stormux.org/storm/cthulhu/internal/webscripts"
)

// The native caller supplies a complete, fresh, bounded application window
// list, and separately checks the candidate's process, state and geometry.
func foregroundWindowReplaced(previous, candidate ObjectID, windows []ObjectID) bool {
	return previous.Valid() && candidate.Valid() && previous != candidate &&
		previous.BusName == candidate.BusName && slices.Contains(windows, candidate) &&
		!slices.Contains(windows, previous)
}

// Epoch changes with the foreground client, including departure to an empty
// workspace. Moving/resizing the same client does not reset reading ownership.
type ForegroundState struct {
	Client xorg.Foreground
	Epoch  uint64
}

// SetPreferencesProcess scopes geometry-independent foreground matching to the
// UI child launched by this reader. Clear it when that child exits.
func (adapter *Adapter) SetPreferencesProcess(pid int) {
	adapter.preferencesPID.Store(int64(pid))
}

func preferencesForegroundMatches(client xorg.Foreground, pid int, preferencesPID int64) bool {
	return client.Known && client.Window != 0 && preferencesPID > 0 &&
		int64(pid) == preferencesPID && client.PID == pid
}

// Steam Big Picture draws overlays such as Quick Access and the main menu as
// separate Chromium frames inside its one X11 window. Steam moves focus into
// them but never marks their frame active, so the normal active-frame check
// discards that focus. Accept only a confirmed focus gain in a showing frame
// owned by the X11 foreground process itself.
func steamOverlayFocusMatches(client xorg.Foreground, process string, pid int, focusGain, showing, iconified bool) bool {
	return focusGain && showing && !iconified && webscripts.MatchProcess(process) == webscripts.Steam &&
		client.Known && client.Window != 0 && client.PID > 0 && pid == client.PID
}

func foregroundWindowMatches(client xorg.Foreground, pid int, bounds Rectangle) bool {
	if client.PID > 0 && pid > 0 && client.PID != pid {
		return false
	}
	if !bounds.Valid() || client.Width <= 0 || client.Height <= 0 {
		return false
	}
	inner := Rectangle{X: int32(client.X), Y: int32(client.Y), Width: int32(client.Width), Height: int32(client.Height)}
	outer := Rectangle{X: int32(client.OuterX), Y: int32(client.OuterY), Width: int32(client.OuterWidth), Height: int32(client.OuterHeight)}
	frame := Rectangle{X: int32(client.FrameX), Y: int32(client.FrameY), Width: int32(client.FrameWidth), Height: int32(client.FrameHeight)}
	return bounds == inner || bounds == outer ||
		frame.Valid() && bounds == frame ||
		scaledWindowMatches(bounds, inner) || scaledWindowMatches(bounds, outer) || scaledWindowMatches(bounds, frame) ||
		unpositionedWindowMatches(client, pid, bounds, inner)
}

// Some toolkits publish no bounds on the accessible frame itself but give
// the frame's root child window-local bounds (GPUI via AccessKit, whose
// frame extents are all -1). A valid frame rectangle always wins; the
// child rectangle is only a candidate and must still pass
// foregroundWindowMatches, where its 0,0 origin routes to
// unpositionedWindowMatches (same process, exact client size).
func foregroundBounds(frame, rootChild Rectangle) Rectangle {
	if frame.Valid() {
		return frame
	}
	return rootChild
}

// Some GTK 4 X11 frames report screen extents with a 0,0 origin wherever
// the window really is. Accept such a frame only when both sides name the
// same process and the size equals the X11 client
// exactly; a dialog or sibling of a different size still cannot claim it.
func unpositionedWindowMatches(client xorg.Foreground, pid int, bounds, inner Rectangle) bool {
	return client.PID > 0 && pid == client.PID && bounds.X == 0 && bounds.Y == 0 &&
		bounds.Width == inner.Width && bounds.Height == inner.Height
}

// Some Chromium windows report AT-SPI extents in logical pixels while X11
// reports physical pixels. Require the same origin and proportional dimensions
// so a smaller dialog or unrelated sibling cannot claim the foreground client.
func scaledWindowMatches(accessible, xWindow Rectangle) bool {
	if !accessible.Valid() || !xWindow.Valid() || accessible.X != xWindow.X || accessible.Y != xWindow.Y {
		return false
	}
	scaleX := float64(xWindow.Width) / float64(accessible.Width)
	scaleY := float64(xWindow.Height) / float64(accessible.Height)
	if scaleX < 0.5 || scaleX > 3 || scaleY < 0.5 || scaleY > 3 {
		return false
	}
	return math.Abs(scaleX-scaleY) <= 0.01*math.Max(scaleX, scaleY)
}

// A menu popup remains within the foreground application's AT-SPI bus even
// when its own accessible frame does not match the X11 foreground client's
// bounds. The caller must confirm an active menu window or a focused menu item.
func foregroundMenuPopupMatches(client xorg.Foreground, foregroundWindow, popupWindow ObjectID, pid int, menuContext bool) bool {
	return menuContext && client.Window != 0 && foregroundWindow.Valid() && popupWindow.Valid() &&
		foregroundWindow != popupWindow && foregroundWindow.BusName == popupWindow.BusName &&
		(client.PID <= 0 || pid <= 0 || client.PID == pid)
}
