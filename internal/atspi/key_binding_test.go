// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import "testing"

func TestSplitKeyBinding(t *testing.T) {
	for _, test := range []struct{ binding, mnemonic, accelerator string }{
		{"", "", ""},
		{"n", "n", ""},
		{"f;<Alt>f;", "f", ""},
		{"n;<Alt>f:n;<Primary>n", "n", "<Primary>n"},
		{";;Ctrl+N", "", "Ctrl+N"},
		{"c;;Ctrl+;", "c", "Ctrl+;"},
	} {
		mnemonic, accelerator := splitKeyBinding(test.binding)
		if mnemonic != test.mnemonic || accelerator != test.accelerator {
			t.Errorf("%q = %q, %q", test.binding, mnemonic, accelerator)
		}
	}
}
