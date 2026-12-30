// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

// heldTestKeys keeps the confirming key down after its form closes.
type heldTestKeys struct {
	uiTestKeys
	held atomic.Bool
}

func (keys *heldTestKeys) InternalUIEchoActive() bool { return keys.held.Load() }

func TestInternalUIOnlyApplicationActionsWaitForRelease(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	keys := &heldTestKeys{}
	keys.session.Store(1)
	keys.held.Store(true)
	source := &uiTestActions{keys: &keys.uiTestKeys, object: atspi.NewObjectID(":1.42", "/button"), invoked: make(chan string, 1)}
	typed := &heldEmojiSource{typed: make(chan string, 1)}
	output := &ocrTestOutput{speech: make(chan speechRequest, 16)}
	ui := &internalUI{keys: keys, actions: source, interest: source, emojiSource: typed, speech: output, gate: &focusGate{}, events: make(chan input.CommandEvent, 16), requests: make(chan internalUIRequest, 1), done: make(chan struct{})}
	go ui.run(ctx)
	defer func() { cancel(); <-ui.done }()
	enter := input.CommandEvent{Command: input.InternalUIKey, UISession: 1, Chord: input.CommandChord{Symbol: 0xff0d}}

	// A reader form returns its values while Enter is still down.
	result, err := ui.Open(ctx, tentaclewire.Form{Title: "Example", Elements: []tentaclewire.Element{{ID: "entry", Label: "Code", Kind: tentaclewire.Entry}}})
	if err != nil {
		t.Fatal(err)
	}
	ui.Handle(enter)
	select {
	case submitted := <-result:
		if submitted.Err != nil || submitted.Activated != "entry" {
			t.Fatalf("form=%+v", submitted)
		}
	case <-ctx.Done():
		t.Fatal("form result waited for the held key")
	}

	// The application's own action can open a menu, so it waits.
	keys.session.Store(1)
	ui.Handle(input.CommandEvent{Command: input.ShowActions, UISession: 1})
	ui.Handle(enter)
	select {
	case action := <-source.invoked:
		t.Fatalf("%s ran under a held key", action)
	case <-time.After(50 * time.Millisecond):
	}
	keys.held.Store(false)
	select {
	case <-source.invoked:
	case <-ctx.Done():
		t.Fatal("action did not run after release")
	}

	// Typed emoji would be swallowed by the held keyboard capture.
	keys.held.Store(true)
	go ui.selectEmoji(ctx, "x", "example", false)
	select {
	case <-typed.typed:
		t.Fatal("emoji typed under a held key")
	case <-time.After(50 * time.Millisecond):
	}
	keys.held.Store(false)
	select {
	case <-typed.typed:
	case <-ctx.Done():
		t.Fatal("emoji was not typed after release")
	}
}

type heldEmojiSource struct{ typed chan string }

func (source *heldEmojiSource) TypeText(_ context.Context, text string) error {
	source.typed <- text
	return nil
}
