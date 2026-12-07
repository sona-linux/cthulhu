// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version.

// This program is distributed in the hope that it will be useful, but WITHOUT
// ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for
// more details.

// You should have received a copy of the GNU General Public License along with
// this program. If not, see <https://www.gnu.org/licenses/gpl-3.0.html>.

package app

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

// completionSpeaker holds each SpeakAndWait call until the test releases it,
// standing in for the backend's END notification.
type completionSpeaker struct {
	controlledSpeaker
	waited chan speechCall
}

func (speaker *completionSpeaker) SpeakAndWait(ctx context.Context, text string, _ func()) error {
	call := speechCall{text: text, done: make(chan struct{})}
	select {
	case speaker.waited <- call:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-call.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func waitForSpeaking(t *testing.T, worker *speechWorker, want bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for worker.Speaking() != want {
		if time.Now().After(deadline) {
			t.Fatalf("Speaking() did not become %v", want)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestSpeakingCoversAwaitedSpeechUntilEnd(t *testing.T) {
	speaker := &completionSpeaker{
		controlledSpeaker: controlledSpeaker{calls: make(chan speechCall, 4)},
		waited:            make(chan speechCall, 4),
	}
	worker := newSpeechWorker(slog.New(slog.DiscardHandler), speaker)
	if worker.Speaking() {
		t.Fatal("stopped worker reported speech")
	}
	if err := worker.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { worker.Stop(context.Background()) })

	worker.Enqueue(speechRequest{Text: "Game text", Role: "system", Cause: "remote-speak-text", AwaitEnd: true})
	var call speechCall
	select {
	case call = <-speaker.waited:
	case <-time.After(time.Second):
		t.Fatal("awaited speech did not use the completion path")
	}
	if call.text != "Game text" {
		t.Fatalf("spoken = %q", call.text)
	}
	if !worker.Speaking() {
		t.Fatal("Speaking() was false before END")
	}
	close(call.done)
	waitForSpeaking(t, worker, false)
}

func TestSpeakingEndsWhenAwaitedSpeechIsInterrupted(t *testing.T) {
	speaker := &completionSpeaker{
		controlledSpeaker: controlledSpeaker{calls: make(chan speechCall, 4)},
		waited:            make(chan speechCall, 4),
	}
	worker := newSpeechWorker(slog.New(slog.DiscardHandler), speaker)
	if err := worker.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { worker.Stop(context.Background()) })

	worker.Enqueue(speechRequest{Text: "Long text", Cause: "remote-speak-text", AwaitEnd: true})
	var active speechCall
	select {
	case active = <-speaker.waited:
	case <-time.After(time.Second):
		t.Fatal("awaited speech did not start")
	}
	worker.Interrupt()
	// The backend answers CANCEL by ending the waited utterance, and the
	// barrier cancels once more after delivery settles.
	close(expectSpeechCall(t, &speaker.controlledSpeaker, "cancel").done)
	if !worker.Speaking() {
		t.Fatal("Speaking() ended before the backend reported CANCEL")
	}
	close(active.done)
	close(expectSpeechCall(t, &speaker.controlledSpeaker, "cancel").done)
	waitForSpeaking(t, worker, false)
}

func TestSpeakingChangesWakeAtStartAndEnd(t *testing.T) {
	speaker := &completionSpeaker{
		controlledSpeaker: controlledSpeaker{calls: make(chan speechCall, 4)},
		waited:            make(chan speechCall, 4),
	}
	worker := newSpeechWorker(slog.New(slog.DiscardHandler), speaker)
	if err := worker.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { worker.Stop(context.Background()) })
	expectWake := func(want bool) {
		t.Helper()
		select {
		case <-worker.SpeakingChanges():
		case <-time.After(time.Second):
			t.Fatalf("no wake for Speaking() = %v", want)
		}
		if worker.Speaking() != want {
			t.Fatalf("Speaking() = %v after wake, want %v", !want, want)
		}
	}
	worker.Enqueue(speechRequest{Text: "Game text", Cause: "remote-speak-text", AwaitEnd: true})
	expectWake(true)
	call := <-speaker.waited
	select {
	case <-worker.SpeakingChanges():
		t.Fatal("woke while speech continued")
	case <-time.After(20 * time.Millisecond):
	}
	close(call.done)
	expectWake(false)
}
