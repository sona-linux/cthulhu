// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"git.stormux.org/storm/cthulhu/internal/input"
	common "git.stormux.org/storm/screenreader-common/internalui"
	"testing"
	"time"
)

func TestInternalUIRichFormUsesExistingCaptureAndTypedValues(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	keys := &uiTestKeys{}
	output := &ocrTestOutput{speech: make(chan speechRequest, 16)}
	ui := &internalUI{keys: keys, speech: output, gate: &focusGate{}, events: make(chan input.CommandEvent, 16), requests: make(chan internalUIRequest, 1), done: make(chan struct{})}
	go ui.run(ctx)
	defer func() { cancel(); <-ui.done }()
	form := common.Form{Type: common.TabForm, Title: "Settings", Tabs: []common.Tab{{ID: "page", Label: "Page", Controls: []common.Control{
		{ID: "amount", Label: "Amount", Kind: common.Number, Number: 2, Min: 0, Max: 10, Step: 0.5},
		{ID: "ok", Label: "OK", Kind: common.Button, Action: "save"},
	}}}}
	// An unsupported local-only backend must still refuse authorization.
	if _, err := ui.OpenUI(ctx, form, true); err == nil {
		t.Fatal("local-only capture silently downgraded")
	}
	result, err := ui.OpenUI(ctx, form, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, symbol := range []uint32{0xff09, 0xff52, 0xff09, 0xff0d} {
		ui.Handle(input.CommandEvent{Command: input.InternalUIKey, UISession: 1, Chord: input.CommandChord{Symbol: symbol}})
	}
	select {
	case got := <-result:
		if got.Err != nil || got.Cancelled || got.Activated != "save" || got.Controls["page.amount"].Number != 3 || keys.InternalUISession() != 0 {
			t.Fatal("rich form submission or release failed")
		}
	case <-ctx.Done():
		t.Fatal("rich form timed out")
	}
}
