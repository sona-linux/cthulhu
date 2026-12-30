// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import "strings"

// SpellingErrorEvent reports what an application's spelling dialog now shows.
// The adapter creates it after the native event which changed the dialog.
const SpellingErrorEvent = "cthulhu:spelling-error"

// SpellingError is the word a spelling dialog is asking about. A finished check
// has only a Message. SuggestionLabel comes from the application.
type SpellingError struct {
	Word            string
	Suggestion      string
	SuggestionLabel string
	Message         string
	// Sentence holds the word, when the application shows it.
	Sentence string
	// Position tells one occurrence of a word from the next. It is opaque, and
	// empty when the application does not show where the word is.
	Position string
}

type spellingDialog int

const (
	noSpellingDialog spellingDialog = iota
	gtkSpellingDialog
	libreOfficeSpellingDialog
	thunderbirdSpellingDialog
)

// spellingApplication names the dialog an application can show. Dialogs are
// recognized by application and structure, never by their translated titles.
func spellingApplication(process string) spellingDialog {
	switch {
	case process == "pluma" || process == "gedit":
		return gtkSpellingDialog
	case IsLibreOfficeProcess(process):
		return libreOfficeSpellingDialog
	case strings.EqualFold(process, "thunderbird") || strings.EqualFold(process, "thunderbird-bin"):
		return thunderbirdSpellingDialog
	}
	return noSpellingDialog
}

// isCaption reports a label which names another control. GTK dialogs do not
// always relate a caption to a plain label, but captions end with a colon.
func isCaption(label string) bool {
	return strings.HasSuffix(strings.TrimSpace(label), ":") || strings.HasSuffix(strings.TrimSpace(label), "：")
}

// thunderbirdSpellingFocus counts the words Thunderbird has stopped at. It
// shows no position, and a repeated word changes nothing in its dialog, but it
// focuses the replacement entry for every word.
type thunderbirdSpellingFocus struct {
	element string
	moved   bool
	words   int
}

// nextWord reports focus which Thunderbird moved for a new word, rather than
// the user. Real moves send a focus event and then a focused state; focusing
// the entry again sends only the state. Coming from a button which finishes
// with a word is also a new word: Tab does not lead from those to the entry.
func (focus *thunderbirdSpellingFocus) nextWord(eventType, element string) bool {
	previous, moved := focus.element, focus.moved
	focus.element, focus.moved = element, eventType == FocusEvent
	if element != "ReplaceWordInput" {
		return false
	}
	next := false
	if previous == element {
		next = !moved && eventType == FocusedStateEvent
	} else {
		switch previous {
		case "Ignore", "IgnoreAll", "Replace", "ReplaceAll", "AddToDictionary":
			next = true
		}
	}
	if next {
		focus.words++
	}
	return next
}
