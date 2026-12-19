// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import "testing"

func TestTextErrorAttributes(t *testing.T) {
	for _, test := range []struct {
		name              string
		values            map[string]string
		spelling, grammar bool
	}{
		{"Gecko spelling", map[string]string{"invalid": "spelling"}, true, false},
		{"grammar is not spelling", map[string]string{"invalid": "grammar", "underline": "error"}, false, true},
		{"Chromium combined", map[string]string{"invalid": "spelling,grammar"}, true, true},
		{"combined whitespace", map[string]string{"invalid": " grammar, spelling "}, true, true},
		{"GTK error underline", map[string]string{"underline": "error"}, true, false},
		{"grammar underline", map[string]string{"underline": "grammar"}, false, true},
		{"LibreOffice spelling", map[string]string{"text-spelling": "misspelled"}, true, false},
		{"spelling alias", map[string]string{"invalid-spelling": "true"}, true, false},
		{"generic invalid", map[string]string{"invalid": "true"}, false, false},
		{"not a substring", map[string]string{"invalid": "not-spelling"}, false, false},
		{"normal", map[string]string{"underline": "single", "text-spelling": "none"}, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := TextAttributesMisspelled(test.values); got != test.spelling {
				t.Errorf("spelling = %v, want %v", got, test.spelling)
			}
			if got := TextAttributesGrammarError(test.values); got != test.grammar {
				t.Errorf("grammar = %v, want %v", got, test.grammar)
			}
		})
	}
}

func TestTextErrorsInRange(t *testing.T) {
	runs := []TextAttributeRun{
		{Start: 0, End: 4, Values: map[string]string{}},
		{Start: 4, End: 8, Values: map[string]string{"invalid": "spelling"}},
		{Start: 8, End: 12, Values: map[string]string{"invalid": "grammar"}},
	}
	for _, test := range []struct {
		start, end        int
		spelling, grammar bool
	}{
		{0, 4, false, false}, {0, 8, true, false}, {8, 12, false, true},
		{0, 12, true, true}, {8, 8, false, false}, {12, 20, false, false},
	} {
		spelling, grammar := TextErrorsInRange(runs, test.start, test.end)
		if spelling != test.spelling || grammar != test.grammar {
			t.Fatalf("[%d,%d): %v %v", test.start, test.end, spelling, grammar)
		}
	}
}
