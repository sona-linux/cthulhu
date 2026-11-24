// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"testing"
	"time"
)

func TestBehaviorTouchActivityQuietsMouseReviewBriefly(t *testing.T) {
	var activity touchActivity
	if activity.recent(time.Second) {
		t.Fatal("no touch yet must not quiet mouse review")
	}
	activity.mark()
	if !activity.recent(time.Second) {
		t.Fatal("touch just now must quiet mouse review")
	}
	activity.last.Store(time.Now().Add(-2 * time.Second).UnixNano())
	if activity.recent(time.Second) {
		t.Fatal("old touch must not quiet mouse review")
	}
	var missing *touchActivity
	if missing.recent(time.Second) {
		t.Fatal("nil activity must never quiet mouse review")
	}
}
