// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"log/slog"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/presentation"
)

// A browser rendering one frame per second reports a second of typing as one
// insertion. With key echo off it is as silent as each character would be.
func TestBatchedTypingFollowsKeyEcho(t *testing.T) {
	composer := atspi.Snapshot{BusName: ":1.42", Path: "/composer", Role: "entry", Editable: true}
	paragraph := atspi.Snapshot{BusName: ":1.42", Path: "/paragraph", Role: "paragraph", Editable: true, EditableRoot: composer.ID()}
	for _, test := range []struct {
		name string
		echo bool
		keys []string
		want string
	}{
		{"echo off", false, []string{"g", "u", "e", "s", "s"}, ""},
		{"echo on", true, []string{"g", "u", "e", "s", "s"}, "guess"},
		{"paste is not typing", false, []string{"Control_L", "v"}, "guess"},
	} {
		t.Run(test.name, func(t *testing.T) {
			tracker := &input.IntentTracker{}
			for _, key := range test.keys {
				tracker.Observe(input.NewKeyEvent(0, true, key))
			}
			queue := &fakeSpeechQueue{spoken: make(chan string, 4)}
			state := &eventLoopState{focusedID: composer.ID()}
			state.presentationOptions = presentation.DefaultOptions()
			state.presentationOptions.EnableKeyEcho = test.echo
			presenter := eventPresenter{state: state, logger: slog.New(slog.DiscardHandler), speech: queue, inputSource: tracker}
			presenter.speak(atspi.NewEventWithPayload(atspi.TextInsertedEvent, paragraph, "guess"))
			got := ""
			select {
			case got = <-queue.spoken:
			default:
			}
			if got != test.want {
				t.Fatalf("speech = %q, want %q", got, test.want)
			}
		})
	}
}

// A chat composer clears its paragraph after Enter; a busy browser can deliver
// that clear after later keys. The sent message is not read back.
func TestComposerSubmissionClearAfterLaterKeys(t *testing.T) {
	composer := atspi.Snapshot{BusName: ":1.42", Path: "/composer", Role: "entry", Editable: true, Focused: true}
	paragraph := atspi.Snapshot{BusName: ":1.42", Path: "/paragraph", Role: "paragraph", Editable: true,
		EditableRoot: composer.ID(), TextCaretKnown: true}
	for _, test := range []struct {
		name string
		keys []string
		want []string
	}{
		{"Enter then other keys", []string{"Return", "Insert", "a"}, nil},
		{"BackSpace clears", []string{"Return", "BackSpace"}, []string{"Sample message to send"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			tracker := &input.IntentTracker{}
			for _, key := range test.keys {
				tracker.Observe(input.NewKeyEvent(0, true, key))
			}
			got := submittedTextSpeech(t, tracker, atspi.NewEvent(atspi.FocusEvent, composer),
				atspi.NewEventWithPayload(atspi.TextDeletedEvent, paragraph, "Sample message to send"))
			got = got[1:]
			if len(got) != len(test.want) || len(got) != 0 && got[0] != test.want[0] {
				t.Fatalf("speech = %q, want %q", got, test.want)
			}
		})
	}
}
