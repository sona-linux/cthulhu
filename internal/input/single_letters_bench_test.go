// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package input

import "testing"

func BenchmarkSingleLetterOverrides(b *testing.B) {
	b.Run("filter", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if len(WithoutSingleLetters(DesktopKeyboardLayout, nil)) == 0 {
				b.Fatal("no letters were removed")
			}
		}
	})
	overrides := WithoutSingleLetters(DesktopKeyboardLayout, nil)
	b.Run("validate", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := ValidateBindingOverrides(overrides); err != nil {
				b.Fatal(err)
			}
		}
	})
}
