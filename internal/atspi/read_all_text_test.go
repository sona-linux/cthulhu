// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import "testing"

func TestWholeLines(t *testing.T) {
	for text, want := range map[string]string{
		"one\ntwo\nthr": "one\ntwo\n",
		"one\n":         "one\n",
		"a long para":   "a long ",
		"wide\u2003spa": "wide\u2003",
		"unbroken":      "unbroken",
		"":              "",
	} {
		if got := wholeLines(text); got != want {
			t.Errorf("wholeLines(%q) = %q, want %q", text, got, want)
		}
	}
}
