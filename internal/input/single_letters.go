// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package input

import "strings"

// WithoutSingleLetters returns overrides which leave unmodified and shifted
// character keys to the page. Arrows, Enter and every Cthulhu key still work.
// It is recomputed from the saved overrides, never saved itself.
func WithoutSingleLetters(layout KeyboardLayout, overrides []BindingOverride) []BindingOverride {
	removed := make(map[Command][]string)
	for _, row := range BindingRows(layout, overrides) {
		if row.Scope != "browse" || row.Keys == "" {
			continue
		}
		kept, single := []string{}, false
		for _, key := range strings.Split(row.Keys, "; ") {
			chord, err := ParseCommandChord(key)
			if err == nil && !chord.CthulhuModifier && chord.Modifiers&^1 == 0 && chord.Symbol > ' ' && chord.Symbol < 0x7f {
				single = true
				continue
			}
			kept = append(kept, key)
		}
		if single {
			removed[row.Command] = kept
		}
	}
	result := make([]BindingOverride, 0, len(overrides)+len(removed))
	for _, override := range overrides {
		if _, replaced := removed[override.Command]; !replaced || override.Layout != layout || override.Scope != "browse" {
			result = append(result, override)
		}
	}
	for command, keys := range removed {
		result = append(result, BindingOverride{Layout: layout, Scope: "browse", Command: command, Keys: keys})
	}
	return result
}
