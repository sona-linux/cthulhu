// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"testing"

	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/remote"
)

func TestWineTypingEchoUsesLiveSettings(t *testing.T) {
	settings := config.DefaultSettings()
	live := &liveSettings{}
	live.Store(settings)
	speech := &remoteSpeechQueue{}
	braille := &remoteBrailleQueue{running: true}
	presenter := remoteSpeech{speech: speech, braille: braille, live: live}
	owner := newWineEventPresenter(func(_ remote.AccessibleEvent, message string) bool {
		return presenter.presentMessage(message, "wine-accessible-event")
	})
	defer owner.Close()
	presenter.wine = owner
	presenter.PresentAccessibleEvent(remote.AccessibleEvent{SourceID: "edit", EventType: "focus", Role: "edit"})
	owner.flush()
	check := func(text, kind string, want bool) {
		t.Helper()
		beforeSpeech, beforeBraille := len(speech.requests), len(braille.text)
		accepted := presenter.PresentAccessibleEvent(remote.AccessibleEvent{
			SourceID: "edit", EventType: "text", Name: text, States: "start=1 end=1 kind=" + kind,
		})
		if accepted != want {
			t.Errorf("%q kind=%s accepted=%v, want %v", text, kind, accepted, want)
		}
		if !want {
			if len(speech.requests) != beforeSpeech || len(braille.text) != beforeBraille {
				t.Errorf("disabled typing %q reached output", text)
			}
			return
		}
		if len(speech.requests) != beforeSpeech+1 || speech.requests[beforeSpeech].Text != text ||
			len(braille.text) != beforeBraille+1 || braille.text[beforeBraille] != text {
			t.Errorf("enabled action %q missing from speech or braille", text)
		}
	}
	for _, text := range []string{"A", "a", "a", "É", "𐐀", "7", "!", "😀", "space", "tab", "new line"} {
		check(text, "8", true)
	}
	settings.EnableKeyEcho = false
	settings.EnableEchoByCharacter = true
	live.Store(settings)
	for _, text := range []string{"a", "7", "!", "space", "tab", "new line"} {
		check(text, "8", false)
	}
	// Reading, deletion and selection remain available with key echo disabled.
	for _, action := range []struct{ text, kind string }{
		{"a", "5"}, {"a", "7"}, {"line of text", "1"}, {"a selected", "2"}, {"a deleted", "4"},
	} {
		check(action.text, action.kind, true)
	}
	settings.EnableKeyEcho = true
	settings.EnableEchoByCharacter = false
	settings.EnableAlphabeticKeys = false
	settings.EnableNumericKeys = false
	settings.EnablePunctuationKeys = false
	settings.EnableSpace = false
	settings.EnableActionKeys = false
	live.Store(settings)
	for _, text := range []string{"A", "é", "𐐀", "7", "!", "😀", "space", "tab", "new line", "́"} {
		check(text, "8", false)
	}
	settings.EnableEchoByCharacter = true
	live.Store(settings)
	for _, text := range []string{"A", "é", "7", "!", "😀", "space", "́"} {
		check(text, "8", true)
	}
	for _, text := range []string{"tab", "new line"} {
		check(text, "8", false)
	}
	settings.EnableEchoByCharacter = false
	settings.EnableDiacriticalKeys = true
	settings.EnableActionKeys = true
	live.Store(settings)
	for _, text := range []string{"́", "tab", "new line"} {
		check(text, "8", true)
	}
	settings = config.DefaultSettings()
	live.Store(settings)
	check("a", "8", true)
}

func TestWineTypingEchoFiltersCategoriesIndependently(t *testing.T) {
	for _, tc := range []struct {
		name, blocked, allowed string
		disable                func(*config.Settings)
	}{
		{"alphabetic", "É", "7", func(s *config.Settings) { s.EnableAlphabeticKeys = false }},
		{"numeric", "7", "a", func(s *config.Settings) { s.EnableNumericKeys = false }},
		{"punctuation", "!", "a", func(s *config.Settings) { s.EnablePunctuationKeys = false }},
		{"symbol", "😀", "a", func(s *config.Settings) { s.EnablePunctuationKeys = false }},
		{"space", "space", "a", func(s *config.Settings) { s.EnableSpace = false }},
		{"action", "tab", "space", func(s *config.Settings) { s.EnableActionKeys = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := config.DefaultSettings()
			tc.disable(&settings)
			if wineTypingEchoEnabled(tc.blocked, settings) {
				t.Errorf("disabled category echoed %q", tc.blocked)
			}
			if !wineTypingEchoEnabled(tc.allowed, settings) {
				t.Errorf("unrelated category suppressed %q", tc.allowed)
			}
		})
	}
}
