// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import "testing"

func TestThunderbirdSpellingFocusFindsNewWords(t *testing.T) {
	const entry = "ReplaceWordInput"
	var focus thunderbirdSpellingFocus
	step := func(eventType, element string, want bool) {
		t.Helper()
		if got := focus.nextWord(eventType, element); got != want {
			t.Fatalf("nextWord(%q, %q) = %v, want %v", eventType, element, got, want)
		}
	}
	move := func(element string, want bool) {
		t.Helper()
		step(FocusEvent, element, want)
		step(FocusedStateEvent, element, false)
	}
	move("Recheck", false)
	move(entry, false)
	step(FocusedStateEvent, entry, true)
	step(FocusedStateEvent, entry, true)
	move("CheckWord", false)
	move(entry, false) // The user went back.
	move("CheckWord", false)
	move("SuggestedList", false)
	move("Ignore", false)
	move(entry, true) // The button moved to the next word.
	if focus.words != 3 {
		t.Fatalf("words = %d, want 3", focus.words)
	}
}

func TestSpellingApplicationAndCaptions(t *testing.T) {
	for process, want := range map[string]spellingDialog{"pluma": gtkSpellingDialog, "gedit": gtkSpellingDialog,
		"soffice.bin": libreOfficeSpellingDialog, "thunderbird": thunderbirdSpellingDialog, "firefox": noSpellingDialog, "": noSpellingDialog} {
		if got := spellingApplication(process); got != want {
			t.Errorf("spellingApplication(%q) = %v, want %v", process, got, want)
		}
	}
	for label, want := range map[string]bool{"Change to:": true, "Change to: ": true, "拼写错误：": true, "tset": false, "": false} {
		if got := isCaption(label); got != want {
			t.Errorf("isCaption(%q) = %v, want %v", label, got, want)
		}
	}
}
