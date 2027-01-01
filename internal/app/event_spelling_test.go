// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"io"
	"log/slog"
	"reflect"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
)

func newSpellingHandler() (*accessibilityEventHandler, *fakeSpeechQueue, atspi.Event) {
	event := calcTestEvent(atspi.SpellingErrorEvent, "/dialog", "", "")
	event.Source.ApplicationProcess = "example"
	state := &eventLoopState{}
	state.owner = windowOwner{window: event.Window, applicationBus: event.Source.BusName}
	speech := &fakeSpeechQueue{spoken: make(chan string, 8)}
	settings := config.DefaultSettings()
	settings.Reading.SpellMisspelledWord = false
	live := &liveSettings{}
	live.Store(settings)
	return &accessibilityEventHandler{state: state, logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		speech: speech, focusGate: newFocusGate(nil), live: live}, speech, event
}

func expectSpelling(t *testing.T, speech *fakeSpeechQueue, want string) {
	t.Helper()
	got := ""
	select {
	case got = <-speech.spoken:
	default:
	}
	if got != want {
		t.Fatalf("spelling speech = %q, want %q", got, want)
	}
}

func TestSpellingDialogSpeaksEachOccurrenceOnce(t *testing.T) {
	handler, speech, event := newSpellingHandler()
	show := func(spelling atspi.SpellingError, want string) {
		t.Helper()
		event.Spelling = &spelling
		if !handler.handleSpelling(event) {
			t.Fatal("spelling event reached ordinary presentation")
		}
		expectSpelling(t, speech, want)
	}
	first := atspi.SpellingError{Word: "tset", Suggestion: "test", SuggestionLabel: "Change to", Position: "4"}
	show(first, "Misspelled word: tset. Change to: test")
	show(first, "")
	other := first
	other.Suggestion = "set"
	show(other, "") // Moving through suggestions.
	repeated := first
	repeated.Position = "9"
	show(repeated, "Misspelled word: tset. Change to: test")
	show(atspi.SpellingError{Word: "qqx", SuggestionLabel: "Change to", Position: "12"}, "Misspelled word: qqx. No suggestions.")
	show(atspi.SpellingError{Word: "zzx", Suggestion: "zzx", Position: "15"}, "Misspelled word: zzx. No suggestions.")
	show(atspi.SpellingError{Message: "Finished"}, "Finished")
	show(atspi.SpellingError{Message: "Finished"}, "")
}

func TestSpellingDialogReadsWordAgainAfterReturning(t *testing.T) {
	handler, speech, event := newSpellingHandler()
	event.Spelling = &atspi.SpellingError{Word: "tset", Suggestion: "test"}
	handler.handleSpelling(event)
	expectSpelling(t, speech, "Misspelled word: tset. test")
	handler.state.clearOwnedFocus(nil, nil, nil, speech)
	handler.handleSpelling(event)
	expectSpelling(t, speech, "Misspelled word: tset. test")
}

func TestSpellingDialogStaysQuietOutsideOwnedWindow(t *testing.T) {
	handler, speech, event := newSpellingHandler()
	event.Spelling = &atspi.SpellingError{Word: "tset"}
	handler.state.owner.window.Path = "/other"
	if !handler.handleSpelling(event) {
		t.Fatal("unowned spelling event reached ordinary presentation")
	}
	expectSpelling(t, speech, "")
	event.Type = atspi.AccessibleNameEvent
	if handler.handleSpelling(event) {
		t.Fatal("ordinary event was consumed")
	}
}

func TestSpellingDialogOptionalLettersAndSentence(t *testing.T) {
	spelling := atspi.SpellingError{Word: "Tset", Suggestion: "Test", SuggestionLabel: "Change to", Sentence: "Tset it."}
	reading := config.DefaultSettings().Reading
	if !reading.SpellMisspelledWord || reading.SpeakMisspelledSentence {
		t.Fatal("letters must default on and the sentence off")
	}
	if got, want := spellingSpeech(spelling, reading), []string{"Misspelled word: Tset", "Change to: Test"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("default chunks = %q, want %q", got, want)
	}
	reading.SpeakMisspelledSentence = true
	chunks := spellingSpeech(spelling, reading)
	if want := []string{"Misspelled word: Tset", "Change to: Test", "Sentence: Tset it."}; !reflect.DeepEqual(chunks, want) {
		t.Fatalf("chunks = %q, want %q", chunks, want)
	}
	request := speechRequest{Chunks: chunks}
	spellAfterFirstChunk(&request, spelling.Word)
	if want := []string{"Misspelled word: Tset", "T", "s", "e", "t", "Change to: Test", "Sentence: Tset it."}; !reflect.DeepEqual(request.Spelling, want) {
		t.Fatalf("parts = %q, want %q", request.Spelling, want)
	}
	if want := []bool{true, false, false, false, false, true, true}; !reflect.DeepEqual(request.SpellingWords, want) || !request.Character || request.Chunks != nil {
		t.Fatalf("words = %v, character = %t, chunks = %q", request.SpellingWords, request.Character, request.Chunks)
	}
	spelling.Sentence = "" // Thunderbird has none.
	if got := spellingSpeech(spelling, reading); len(got) != 2 {
		t.Fatalf("missing sentence was announced: %q", got)
	}
}
