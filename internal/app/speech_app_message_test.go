// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"log/slog"
	"slices"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
)

// FastSMRW names the timeline it switches to, then selects its row, which
// reads the same name. Only that repeat may be skipped.
func TestSelectionDoesNotRepeatAppMessage(t *testing.T) {
	message := speechRequest{Text: "Home", Role: "system", Cause: "remote-present-message"}
	row := speechRequest{Text: "Home", Role: "table cell", Cause: atspi.SelectionChangedEvent}
	for _, test := range []struct {
		name    string
		between func(*speechWorker)
		row     speechRequest
		want    bool // the row is spoken
	}{
		{name: "same words", row: row},
		{name: "focus with the same words", row: speechRequest{Text: " Home ", Role: "table cell", Cause: atspi.FocusEvent}},
		{name: "different words", row: speechRequest{Text: "Home 2 new", Role: "table cell", Cause: atspi.SelectionChangedEvent}, want: true},
		{name: "typed text", row: speechRequest{Text: "Home", Role: "entry", Cause: atspi.TextInsertedEvent}, want: true},
		{name: "another message", row: message, want: true},
		{name: "after a key", row: row, want: true, between: func(worker *speechWorker) {
			worker.InterruptForInput(input.Event{Pressed: true, Timestamp: 2000, Keycode: 116})
		}},
		{name: "after an interruption", row: row, want: true, between: func(worker *speechWorker) { worker.Interrupt() }},
		{name: "after other speech", row: row, want: true, between: func(worker *speechWorker) {
			worker.Enqueue(speechRequest{Text: "Saved", Role: "system", Cause: "notifications"})
		}},
		{name: "much later", row: row, want: true, between: func(worker *speechWorker) {
			worker.appMessage.at = worker.appMessage.at.Add(-2 * time.Second)
		}},
		{name: "second row", row: row, want: true, between: func(worker *speechWorker) { worker.Enqueue(row) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			worker := newSpeechWorker(slog.New(slog.DiscardHandler), nil)
			worker.running = true // requests stay queued without a backend
			worker.Enqueue(message)
			if test.between != nil {
				test.between(worker)
			}
			before := len(worker.pending)
			worker.Enqueue(test.row)
			if spoken := len(worker.pending) > before; spoken != test.want {
				t.Fatalf("spoken = %v, want %v; queue = %+v", spoken, test.want, worker.pending)
			}
		})
	}

	// The presenter keeps the row's ancestors on a selection outside browse
	// mode, where they are never spoken.
	worker := newSpeechWorker(slog.New(slog.DiscardHandler), nil)
	worker.running = true
	presenter := eventPresenter{state: &eventLoopState{}, logger: slog.New(slog.DiscardHandler), speech: worker}
	for _, name := range []string{"Home", "Notifications", "Home"} {
		next := message
		next.Text = name
		worker.Enqueue(next)
		selected := atspi.NewSnapshot("/"+name, name, "table cell", "", "")
		selected.SpeechContext = []atspi.Snapshot{{Name: "Timelines", Role: "table"}}
		presenter.speak(atspi.NewEvent(atspi.SelectionChangedEvent, selected))
	}
	var queued []string
	for _, request := range worker.pending {
		queued = append(queued, request.Text)
	}
	if !slices.Equal(queued, []string{"Home", "Notifications", "Home"}) {
		t.Fatalf("queued = %q", queued)
	}
}
