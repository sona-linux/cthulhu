// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package presentation

import "testing"

func TestSpokenAccelerator(t *testing.T) {
	for value, want := range map[string]string{
		"":                  "",
		"Ctrl+N":            "Ctrl+N",
		"<Primary>n":        "Control n",
		"<Shift><Control>s": "Shift Control s",
	} {
		if got := spokenAccelerator(value); got != want {
			t.Errorf("%q = %q, want %q", value, got, want)
		}
	}
}
