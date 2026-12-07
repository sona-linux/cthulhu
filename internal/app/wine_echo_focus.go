// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"slices"
	"strings"

	"git.stormux.org/storm/cthulhu/internal/remote"
)

// wineEchoEditField accepts the helper's AT-SPI entry role and the "edit"
// role that older helpers send.
func wineEchoEditField(event remote.AccessibleEvent) bool {
	switch strings.ToLower(event.Role) {
	case "entry", "edit":
	default:
		return false
	}
	return !wineProtected(event) && !slices.Contains(strings.Split(event.States, ", "), "read only")
}

// wineProtected reports a password field in any helper version: older ones
// mark it by description, current ones by role, and both by state.
func wineProtected(event remote.AccessibleEvent) bool {
	return event.Role == "password text" || event.Description == "password" ||
		slices.Contains(strings.Split(event.States, ", "), "password")
}

// Raw key names need current desktop ownership as well as Wine's last control.
// Text insertion feedback already passes the helper's focused-editor checks.
func (owner *wineEventPresenter) EditFieldFocused() bool {
	owner.mu.Lock()
	defer owner.mu.Unlock()
	if owner.closed || !owner.editable || owner.protected || owner.focused == "" ||
		owner.foreground == nil || owner.titles == nil {
		return false
	}
	foreground, title := owner.foreground.Foreground(), owner.titles.ForegroundTitle()
	return foreground.Client.Known && foreground.Client.Window != 0 &&
		foreground.Epoch == owner.echoEpoch && title.Epoch == foreground.Epoch &&
		title.Title.Window == foreground.Client.Window && title.Title.Wine && title.Title.Focused &&
		equivalentWindowTitles(title.Title.Title, owner.echoTitle)
}
