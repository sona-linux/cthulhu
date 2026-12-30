// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package input

import "testing"

func TestTextAndContainerCommandKeys(t *testing.T) {
	for _, layout := range []KeyboardLayout{DesktopKeyboardLayout, LaptopKeyboardLayout} {
		bindings, err := ResolveCommandBindings(layout, true, nil)
		if err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]Command{
			"Cthulhu+Shift+S": ReadSelectedText, "Cthulhu+W": ReadWindow, "Cthulhu+End": ReadStatusBar,
			"Cthulhu+B": ReadStatusBar, "Cthulhu+Shift+K": ReadLinkAddress, "Cthulhu+E": ShowElementList,
			",": DocumentContainerEnd, "Shift+,": DocumentContainerStart,
		} {
			chord, err := ParseCommandChord(key)
			if err != nil {
				t.Fatal(err)
			}
			if got := bindings[chord]; got != want {
				t.Errorf("layout %d %s = %q, want %q", layout, key, got, want)
			}
			// A shortcut the user already gave this key keeps working.
			scope := "global"
			if !chord.CthulhuModifier {
				scope = "browse"
			}
			command := Quit
			if scope == "browse" {
				command = DocumentNextLink
			}
			saved := []BindingOverride{{Layout: layout, Scope: scope, Command: command, Keys: []string{key}}}
			if err := ValidateBindingOverrides(saved); err != nil {
				t.Errorf("saved shortcut %s was rejected: %v", key, err)
			}
		}
		// Outside browse mode, comma types.
		bindings, err = ResolveCommandBindings(layout, false, nil)
		if err != nil || bindings[CommandChord{Symbol: ','}] != "" {
			t.Errorf("layout %d takes comma outside browse mode: %v", layout, err)
		}
	}
}
