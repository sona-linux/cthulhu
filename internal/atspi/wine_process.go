// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"os"
	"strconv"

	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
	"git.stormux.org/storm/cthulhu/internal/wine/identity"
)

type foregroundPublisher struct {
	pid    int
	window uint64
}

// Owned by the GLib thread and cleared with the foreground client, like the
// Flatpak cache. This resolves processes only; each frame must independently
// identify the foreground X11 client before it can use a cached match.
func (adapter *Adapter) matchesWinePublisher(procRoot string, pid int) bool {
	client := adapter.Foreground().Client
	if client.Window == 0 || client.PID <= 0 || pid <= 0 || pid == client.PID {
		return false
	}
	key := foregroundPublisher{pid: pid, window: client.Window}
	matched, known := adapter.foregroundPublishers[key]
	if !known {
		matched = identity.BrowserPublisherMatches(procRoot, pid, client.PID, uint32(os.Getuid()))
		if adapter.foregroundPublishers == nil || len(adapter.foregroundPublishers) >= 128 {
			adapter.foregroundPublishers = make(map[foregroundPublisher]bool)
		}
		adapter.foregroundPublishers[key] = matched
	}
	return matched
}

// wineFrameRelation says how a Wine Access frame relates to the X11
// foreground client.
type wineFrameRelation uint8

const (
	wineFrameUnrelated wineFrameRelation = iota
	// The frame's own X11 window is the foreground client.
	wineFrameWindow
	// The frame lives inside the foreground Wine virtual desktop. The window
	// manager only sees the desktop's X11 window; the program windows are its
	// children, so the frame's own X11 window can never be the foreground.
	wineFrameDesktop
)

func x11WindowMatches(windowID string, window uint64) bool {
	value, err := strconv.ParseUint(windowID, 10, 32)
	return err == nil && window != 0 && value == window
}

// wineFrame relates a frame's Wine Access X11 attributes to the foreground
// client. Both require the same-user, same-prefix publisher identity. A
// virtual desktop match additionally needs the caller to confirm that the
// frame is Wine's foreground window (its active state), because every window
// in that desktop names the same desktop.
func (adapter *Adapter) wineFrame(procRoot string, pid int, windowID, desktopID string) wineFrameRelation {
	if windowID == "" && desktopID == "" {
		return wineFrameUnrelated
	}
	client := adapter.Foreground().Client
	windowMatch := x11WindowMatches(windowID, client.Window)
	desktopMatch := !windowMatch && x11WindowMatches(desktopID, client.Window)
	if (!windowMatch && !desktopMatch) || !adapter.matchesWinePublisher(procRoot, pid) {
		return wineFrameUnrelated
	}
	if windowMatch {
		return wineFrameWindow
	}
	return wineFrameDesktop
}

func (adapter *Adapter) wineForegroundProcessID(procRoot string, pid int, windowID string) int {
	mapped, _ := adapter.wineFrameCorrelation(procRoot, pid, windowID, "")
	return mapped
}

func (adapter *Adapter) wineFrameCorrelation(procRoot string, pid int, windowID, desktopID string) (int, bool) {
	relation := adapter.wineFrame(procRoot, pid, windowID, desktopID)
	if relation != wineFrameUnrelated {
		return adapter.Foreground().Client.PID, relation == wineFrameDesktop
	}
	return pid, false
}

// nestedWindowMatches correlates a frame inside a Wine virtual desktop with
// the desktop's X11 client. The frame is smaller than the desktop and can
// extend past its edges, so require overlap rather than equal bounds.
func nestedWindowMatches(client xorg.Foreground, bounds Rectangle) bool {
	if !bounds.Valid() || client.Width <= 0 || client.Height <= 0 {
		return false
	}
	left := max(int64(bounds.X), int64(client.X))
	top := max(int64(bounds.Y), int64(client.Y))
	right := min(int64(bounds.X)+int64(bounds.Width), int64(client.X)+int64(client.Width))
	bottom := min(int64(bounds.Y)+int64(bounds.Height), int64(client.Y)+int64(client.Height))
	return right > left && bottom > top
}

// A focused menu popup can have its own X11 window while the main Wine
// window retains native focus. Only a publisher whose main frame is already
// correlated may use the same-bus menu exception used by native toolkits.
// Ordinary sibling frames still require their own matching X11 attribute.
func (adapter *Adapter) wineMenuPopupProcessID(procRoot string, pid int, popup ObjectID, menuContext bool) int {
	client := adapter.Foreground().Client
	if !client.Known || !foregroundMenuPopupMatches(client, adapter.foregroundWindow, popup, client.PID, menuContext) {
		return pid
	}
	if adapter.matchesWinePublisher(procRoot, pid) {
		return client.PID
	}
	return pid
}
