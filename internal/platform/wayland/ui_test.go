// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package wayland

import (
	"context"
	"testing"
)

func TestUpdateInternalUIWaitsForSentUpdateResult(t *testing.T) {
	keyboard := &Keyboard{
		done:      make(chan struct{}),
		uiUpdates: make(chan uiUpdate),
	}
	ctx, cancel := context.WithCancel(context.Background())
	type outcome struct {
		session uint64
		err     error
	}
	outcomes := make(chan outcome, 1)
	go func() {
		session, err := keyboard.updateInternalUi(ctx, 0, false)
		outcomes <- outcome{session: session, err: err}
	}()

	update := <-keyboard.uiUpdates
	cancel()
	select {
	case got := <-outcomes:
		t.Fatalf("sent update was abandoned on cancellation: %+v", got)
	default:
	}
	update.result <- uiReply{session: 9}
	got := <-outcomes
	if got.err != nil || got.session != 9 {
		t.Fatalf("sent update outcome = %+v", got)
	}
}
