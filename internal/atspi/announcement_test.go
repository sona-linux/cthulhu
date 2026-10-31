// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import "testing"

func TestAnnouncementEventIsRegistered(t *testing.T) {
	if AnnouncementEvent != "object:announcement" {
		t.Fatalf("AnnouncementEvent = %q", AnnouncementEvent)
	}
	for _, eventType := range eventTypes {
		if eventType == AnnouncementEvent {
			return
		}
	}
	t.Fatal("object:announcement is not in the registered event types")
}
