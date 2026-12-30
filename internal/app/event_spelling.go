// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"strings"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/review"
)

// spellingPresentation is the last word announced from a spelling dialog. It
// is cleared when the dialog stops owning focus, so returning reads the word.
type spellingPresentation struct {
	window atspi.ObjectID
	error  atspi.SpellingError
}

// handleSpelling announces each word a spelling dialog stops at. Several native
// events describe one change, and moving through suggestions changes nothing
// but the suggestion, so only a new word or position is spoken.
func (handler *accessibilityEventHandler) handleSpelling(event atspi.Event) bool {
	if event.Type != atspi.SpellingErrorEvent {
		return false
	}
	state := handler.state
	if event.Spelling == nil || handler.focusGate.Suspended() || state.owner.window != event.Window {
		return true
	}
	current, previous := *event.Spelling, state.spelling
	handler.logger.Debug("read spelling dialog", "application", event.Source.ApplicationProcess,
		"finished", current.Word == "", "suggested", current.Suggestion != "", "position", current.Position)
	state.spelling = spellingPresentation{window: event.Window, error: current}
	if previous.window == event.Window && previous.error.Word == current.Word &&
		previous.error.Position == current.Position && previous.error.Message == current.Message {
		return true
	}
	reading := config.DefaultSettings().Reading
	if handler.live != nil {
		reading = handler.live.Load().Reading
	}
	chunks := spellingSpeech(current, reading)
	if len(chunks) == 0 {
		return true
	}
	text := strings.Join(chunks, ". ")
	request := speechRequest{Text: text, Chunks: chunks, Role: "system", Cause: event.Type}
	if current.Word != "" && reading.SpellMisspelledWord {
		spellAfterFirstChunk(&request, current.Word)
	}
	handler.speech.Enqueue(request)
	// A flash returns to the replacement entry and its cursor. Braille already
	// shows how the word is spelled.
	if output, ok := handler.brailleOutput.(interface {
		Flash(string, config.BrailleOptions) bool
	}); ok && handler.live != nil {
		output.Flash(text, handler.live.Load().Braille)
	}
	return true
}

// spellAfterFirstChunk keeps the announcement one cancellable queue item, with
// the word's letters between its first chunk and the rest.
func spellAfterFirstChunk(request *speechRequest, word string) {
	chunks := request.Chunks
	request.Chunks = nil
	setReviewSpelling(request, word, review.FlatSpell)
	letters := len(request.Spelling)
	request.Spelling = append(append([]string{chunks[0]}, request.Spelling...), chunks[1:]...)
	request.SpellingVoices = nil
	request.SpellingWords = make([]bool, len(request.Spelling))
	for index := range request.SpellingWords {
		request.SpellingWords[index] = index == 0 || index > letters
	}
}

func spellingSpeech(spelling atspi.SpellingError, reading config.ReadingSettings) []string {
	if spelling.Word == "" {
		if spelling.Message == "" {
			return nil
		}
		return []string{spelling.Message}
	}
	chunks := []string{i18n.Format("Misspelled word: {0}", spelling.Word)}
	switch {
	case spelling.Suggestion == "" || spelling.Suggestion == spelling.Word:
		// Thunderbird offers the word itself when it has nothing better.
		chunks = append(chunks, i18n.T("No suggestions."))
	case spelling.SuggestionLabel == "":
		chunks = append(chunks, spelling.Suggestion)
	default:
		chunks = append(chunks, spelling.SuggestionLabel+": "+spelling.Suggestion)
	}
	if reading.SpeakMisspelledSentence && spelling.Sentence != "" {
		chunks = append(chunks, i18n.Format("Sentence: {0}", spelling.Sentence))
	}
	return chunks
}
