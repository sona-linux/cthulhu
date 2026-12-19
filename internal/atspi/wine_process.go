// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"os"
	"strconv"

	"git.stormux.org/storm/cthulhu/internal/wine/identity"
)

type foregroundPublisher struct {
	pid    int
	window uint64
}

// Owned by the GLib thread and cleared with the foreground client, like the
// Flatpak cache. This resolves processes only; each frame must independently
// supply the foreground X11 window ID before it can use a cached match.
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

func (adapter *Adapter) wineForegroundProcessID(procRoot string, pid int, windowID string) int {
	if adapter.matchesWinePublisher(procRoot, pid) {
		client := adapter.Foreground().Client
		window, err := strconv.ParseUint(windowID, 10, 32)
		if err == nil && window == client.Window {
			return client.PID
		}
	}
	return pid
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
