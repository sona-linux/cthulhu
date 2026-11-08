// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import "testing"

func TestMumbleMessageText(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"[12:34:56]", ""},
		{" \ufdd0[12:34:56]\ufdef \n", ""},
		{"[12:34:56] Username: hello\u2028world \ufdd0界\ufdef", "Username: hello world 界"},
		{"Username: [12:34:56] hello", "Username: [12:34:56] hello"},
		{"Username: hello\n\tworld", "Username: hello world"},
		{" \n\ufdd0\ufdef", ""},
	} {
		if got := mumbleMessageText(test.input); got != test.want {
			t.Errorf("cleanup %q = %q, want %q", test.input, got, test.want)
		}
	}
}
