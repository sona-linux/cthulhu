// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package input

import "testing"

func TestTableBindingsAddOnlyCellMovement(t *testing.T) {
	for _, layout := range []KeyboardLayout{DesktopKeyboardLayout, LaptopKeyboardLayout} {
		custom := []BindingOverride{{Layout: layout, Scope: "browse", Command: DocumentTableRight, Keys: []string{"Ctrl+Alt+Right"}}}
		for _, overrides := range [][]BindingOverride{nil, custom} {
			table, err := ResolveTableBindings(layout, overrides)
			if err != nil {
				t.Fatal(err)
			}
			global, err := ResolveCommandBindings(layout, false, overrides)
			if err != nil {
				t.Fatal(err)
			}
			moves := map[Command]bool{}
			for chord, command := range table {
				if global[chord] == command {
					continue
				}
				if !TableCellCommand(command) {
					t.Errorf("layout %d also takes %v for %s", layout, chord, command)
				}
				moves[command] = true
			}
			if len(moves) != 6 || len(table) != len(global)+6 {
				t.Errorf("layout %d: %d moves, %d extra keys", layout, len(moves), len(table)-len(global))
			}
		}
		table, _ := ResolveTableBindings(layout, custom)
		if table[CommandChord{Symbol: rightKeySymbol, Modifiers: 4 | altModifier}] != DocumentTableRight {
			t.Error("a changed browse shortcut was not used in other tables")
		}
		for key, want := range map[string]Command{
			"Cthulhu+Alt+R": ReadTableRow, "Cthulhu+Alt+C": ReadTableColumn,
			"Cthulhu+Shift+Alt+Left": TableRowStart, "Cthulhu+Shift+Alt+Right": TableRowEnd,
			"Cthulhu+Shift+Alt+Up": TableColumnTop, "Cthulhu+Shift+Alt+Down": TableColumnBottom,
		} {
			chord, err := ParseCommandChord(key)
			if err != nil {
				t.Fatal(err)
			}
			if table[chord] != want {
				t.Errorf("layout %d %s = %q", layout, key, table[chord])
			}
			// A shortcut the user already gave this key keeps working.
			saved := []BindingOverride{{Layout: layout, Scope: "global", Command: Quit, Keys: []string{key}}}
			if err := ValidateBindingOverrides(saved); err != nil {
				t.Errorf("saved shortcut %s was rejected: %v", key, err)
			}
		}
	}
}
