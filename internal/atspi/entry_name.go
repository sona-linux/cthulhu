// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"strings"
	"time"
)

// Only owned event data is retained; native references remain in nativeFocus.
type pendingEntryName struct {
	event                        Event
	deadline                     time.Time
	foregroundEpoch, secureEpoch uint64
}

func (pending *pendingEntryName) observe(event Event, foregroundEpoch, secureEpoch uint64, now time.Time) {
	focusGain := event.Type == FocusEvent || event.Type == FocusedStateEvent && event.Detail1 != 0
	if pending.event.Source.ID().Valid() && ((focusGain && event.Source.ID() != pending.event.Source.ID()) ||
		(event.Source.ID() == pending.event.Source.ID() && (event.Source.Name != "" || event.Source.Defunct ||
			event.Type == FocusedStateEvent && event.Detail1 == 0)) ||
		event.Type == WindowDeactivatedEvent || event.Type == WindowDestroyedEvent) {
		*pending = pendingEntryName{}
	}
	if !focusGain || event.ForegroundMismatch || event.Source.Defunct || event.Source.Name != "" ||
		event.Source.Role != "entry" || !event.Source.Editable || !event.Source.ID().Valid() ||
		!strings.EqualFold(event.Source.ToolkitName, "Gecko") || pending.event.Source.ID().Valid() {
		return
	}
	*pending = pendingEntryName{event: event, deadline: now.Add(350 * time.Millisecond), foregroundEpoch: foregroundEpoch, secureEpoch: secureEpoch}
}

func (pending pendingEntryName) current(focus ObjectID, foregroundEpoch, secureEpoch uint64, now time.Time) bool {
	return focus.Valid() && focus == pending.event.Source.ID() && now.Before(pending.deadline) &&
		foregroundEpoch == pending.foregroundEpoch && secureEpoch == pending.secureEpoch
}
