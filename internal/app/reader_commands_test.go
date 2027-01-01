// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
)

func TestLastSpokenKeepsWholeUtteranceWithoutPrivateText(t *testing.T) {
	worker := newSpeechWorker(slog.New(slog.DiscardHandler), &fakeSpeaker{spoken: make(chan string, 16)})
	worker.history = newSpeechHistory(config.DefaultSpeechHistoryLimit)
	for _, step := range []struct {
		request speechRequest
		want    string
	}{
		{speechRequest{Text: "First, Second", Chunks: []string{"First", "Second"}, Role: "label"}, "First Second"},
		{speechRequest{Text: "secret", Role: "password text"}, "First Second"},
		{speechRequest{Text: "r", Cause: "key-echo"}, "First Second"},
		{speechRequest{Text: "First Second", Cause: "repeat-speech", ExcludeFromHistory: true}, "First Second"},
		{speechRequest{Text: "Third", Role: "label"}, "Third"},
		{speechRequest{Spelling: []string{"Word: ab", "a", "b", "Next"}, SpellingWords: []bool{true, false, false, true}, Character: true}, "Word: ab a b Next"},
		{speechRequest{Text: "First Second", Role: "label"}, "First Second"},
	} {
		if err := worker.deliver(context.Background(), step.request); err != nil {
			t.Fatal(err)
		}
		if got := worker.lastSpoken(); got != step.want {
			t.Fatalf("after %q: last = %q, want %q", step.request.Text, got, step.want)
		}
	}
	if (*speechWorker)(nil).lastSpoken() != "" {
		t.Fatal("missing speech has a last utterance")
	}
}

func TestRepeatAndCopyLastSpeech(t *testing.T) {
	queue := &titleProbeQueue{}
	repeatSpeech(queue, "Example text")
	repeatSpeech(queue, "")
	var copied string
	logger := slog.New(slog.DiscardHandler)
	copyLastSpeech(t.Context(), logger, queue, "Example text", func(_ context.Context, text string) error { copied = text; return nil })
	copyLastSpeech(t.Context(), logger, queue, "Example text", func(context.Context, string) error { return errors.New("no clipboard") })
	want := []string{"Example text", "Nothing has been spoken yet.", "Copied last speech to clipboard.", "Error accessing clipboard"}
	if len(queue.requests) != len(want) || copied != "Example text" {
		t.Fatalf("requests %+v, copied %q", queue.requests, copied)
	}
	for index, request := range queue.requests {
		if request.Text != want[index] || !request.ExcludeFromHistory {
			t.Errorf("request %d = %+v", index, request)
		}
	}
}

func TestSingleLetterToggleSurvivesSettingsChangesAndIsNotSaved(t *testing.T) {
	settings := config.DefaultSettings()
	recorder := &bindingRecorder{}
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, nil)
	worker.live, worker.bindings = &liveSettings{}, recorder
	worker.live.Store(settings)
	var message string
	worker.announce = func(text string) { message = text }
	toggle := func() {
		worker.handleSpeechCommand(t.Context(), input.ToggleSingleLetters)
		<-worker.letterChange.done
	}
	heading := func() input.Command {
		t.Helper()
		bindings, err := input.ResolveCommandBindings(input.KeyboardLayout(settings.KeyboardLayout), true, recorder.values)
		if err != nil {
			t.Fatal(err)
		}
		return bindings[input.CommandChord{Symbol: 'h'}]
	}
	toggle()
	if heading() != "" || message != "Single letter navigation off" {
		t.Fatalf("off: heading %q, said %q", heading(), message)
	}
	if err := worker.applyKeyboard(t.Context(), settings, false); err != nil || heading() != "" {
		t.Fatalf("a settings change restored letters: %v", err)
	}
	if len(worker.settings.KeyBindings) != 0 {
		t.Fatal("the session change entered saved shortcuts")
	}
	recorder.err = errors.New("no keyboard")
	toggle()
	if !worker.live.singleLettersOff.Load() || message != "Single letter navigation cannot be changed." {
		t.Fatalf("failed change: off %v, said %q", worker.live.singleLettersOff.Load(), message)
	}
	recorder.err = nil
	toggle()
	if heading() != input.DocumentNextHeading || message != "Single letter navigation on" {
		t.Fatalf("on: heading %q, said %q", heading(), message)
	}
}

// heldKeys applies bindings only once released, like the native owners.
type heldKeys struct {
	released chan struct{}
	applied  chan []input.BindingOverride
}

func (keys heldKeys) SetKeyBindings(ctx context.Context, overrides []input.BindingOverride) error {
	select {
	case <-keys.released:
		keys.applied <- overrides
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestSingleLetterTogglesDoNotWaitForKeyRelease(t *testing.T) {
	settings := config.DefaultSettings()
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, nil)
	worker.live = &liveSettings{}
	worker.live.Store(settings)
	spoken := make(chan string, 8)
	worker.announce = func(text string) { spoken <- text }
	keys := heldKeys{released: make(chan struct{}), applied: make(chan []input.BindingOverride, 8)}
	worker.bindings = keys
	if err := worker.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The reader key stays held across every press, as when toggling twice.
	for _, want := range []string{"off", "on", "off"} {
		worker.speechCommands <- input.ToggleSingleLetters
		select {
		case text := <-spoken:
			if text != "Single letter navigation "+want {
				t.Fatalf("said %q, want %s", text, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s waited for the keys to be released", want)
		}
	}
	close(keys.released)
	select {
	case overrides := <-keys.applied:
		if len(overrides) == 0 {
			t.Fatal("the last toggle did not reach the keyboard")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("bindings were not applied after release")
	}
	if err := worker.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(keys.applied) != 0 || len(spoken) != 0 {
		t.Fatal("a replaced toggle was still applied or announced")
	}
}

func TestSettingsChangeReplacesPendingSingleLetterChange(t *testing.T) {
	settings := config.DefaultSettings()
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, nil)
	worker.live = &liveSettings{}
	worker.live.Store(settings)
	worker.announce = func(string) {}
	keys := heldKeys{released: make(chan struct{}), applied: make(chan []input.BindingOverride, 8)}
	worker.bindings = keys
	worker.toggleSingleLetters()
	// A settings change that gives up must leave the toggle pending.
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := worker.applyKeyboard(canceled, settings, false); err == nil {
		t.Fatal("a canceled change succeeded while keys were held")
	}
	if worker.letterChange == nil {
		t.Fatal("a failed settings change lost the pending toggle")
	}
	custom := settings
	custom.KeyBindings = []input.BindingOverride{{Layout: input.DesktopKeyboardLayout, Scope: "global", Command: input.Preferences, Keys: []string{"F9"}}}
	finished := make(chan error, 1)
	go func() { finished <- worker.applyKeyboard(t.Context(), custom, false) }()
	close(keys.released)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	var last []input.BindingOverride
	for len(keys.applied) != 0 {
		last = <-keys.applied
	}
	bindings, err := input.ResolveCommandBindings(input.DesktopKeyboardLayout, true, last)
	if err != nil || bindings[input.CommandChord{Symbol: 'h'}] != "" || bindings[input.CommandChord{Symbol: 0xffc6}] != input.Preferences {
		t.Fatalf("an older change landed last: %v", err)
	}
}
