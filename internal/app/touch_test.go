// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/config"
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

type blankSpeech struct{ said chan string }

func (speech blankSpeech) Enqueue(request speechRequest) { speech.said <- request.Text }
func (blankSpeech) Interrupt()                           {}

type blankBraille struct{}

func (blankBraille) EnqueueMessage(string) bool { return true }

func TestBehaviorEmptySpaceSaysBlankOnce(t *testing.T) {
	t.Setenv("DISPLAY", "") // no X display: every point has no window under it
	settings := config.DefaultSettings()
	settings.Reading.EnableTouchScreen = true
	live := &liveSettings{}
	live.Store(settings)
	speech := blankSpeech{said: make(chan string, 8)}
	reviewer := &touchReviewer{logger: slog.New(slog.DiscardHandler), speech: speech, braille: blankBraille{},
		live: live, gate: &focusGate{}, points: make(chan touchPoint, 1)}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go reviewer.run(ctx)
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-speech.said:
			if got != want {
				t.Fatalf("said %q, want %q", got, want)
			}
		case <-time.After(time.Second):
			if want != "" {
				t.Fatalf("said nothing, want %q", want)
			}
		}
	}
	reviewer.request(touchPoint{x: 10, y: 10})
	expect("Blank")
	reviewer.request(touchPoint{x: 20, y: 20})
	select {
	case got := <-speech.said:
		t.Fatalf("moving over more empty space must stay quiet, said %q", got)
	case <-time.After(200 * time.Millisecond):
	}
	reviewer.request(touchPoint{x: 20, y: 20, force: true})
	expect("Blank")
}

func TestTouchReviewerDropsDisabledAndRetiredRequests(t *testing.T) {
	t.Setenv("DISPLAY", "")
	settings := config.DefaultSettings()
	live := &liveSettings{}
	live.Store(settings)
	speech := blankSpeech{said: make(chan string, 8)}
	reviewer := &touchReviewer{logger: slog.New(slog.DiscardHandler), speech: speech, braille: blankBraille{}, live: live, gate: &focusGate{}, points: make(chan touchPoint, 1)}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); reviewer.run(ctx) }()
	defer func() { cancel(); <-done }()
	reviewer.request(touchPoint{force: true})
	select {
	case got := <-speech.said:
		t.Fatalf("disabled touch said %q", got)
	case <-time.After(100 * time.Millisecond):
	}
	settings.Reading.EnableTouchScreen = true
	live.Store(settings)
	reviewer.generation.Add(1)
	reviewer.points <- touchPoint{force: true, generation: 0}
	select {
	case got := <-speech.said:
		t.Fatalf("retired touch said %q", got)
	case <-time.After(100 * time.Millisecond):
	}
	reviewer.request(touchPoint{force: true})
	select {
	case got := <-speech.said:
		if got != "Blank" {
			t.Fatalf("fresh touch said %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("fresh touch was lost")
	}
}

func TestWaylandDoesNotOpenTouchDevice(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	// No reader dependencies: unsupported sessions must return before opening hardware.
	runTouchScreen(t.Context(), slog.New(slog.DiscardHandler), nil, nil, nil, nil)
}
