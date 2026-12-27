// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package input

import "testing"

func TestPointerCommandKeys(t *testing.T) {
	const insert, numLock = 0xff63, 16
	for _, tc := range []struct {
		layout    KeyboardLayout
		symbol    uint32
		cthulhu   bool
		modifiers uint16
		want      Command
	}{
		{DesktopKeyboardLayout, keypadDivideSymbol, false, 0, PointerLeftClick},
		{DesktopKeyboardLayout, keypadMultiplySymbol, false, 0, PointerRightClick},
		{DesktopKeyboardLayout, keypadDivideSymbol, true, 0, PointerMoveToItem},
		{DesktopKeyboardLayout, keypadDivideSymbol, false, numLock, ""},
		{DesktopKeyboardLayout, keypadMultiplySymbol, false, numLock, ""},
		{DesktopKeyboardLayout, keypadDivideSymbol, true, numLock, PointerMoveToItem},
		{LaptopKeyboardLayout, '7', true, 0, PointerLeftClick},
		{LaptopKeyboardLayout, '8', true, 0, PointerRightClick},
		{LaptopKeyboardLayout, '9', true, 0, PointerMoveToItem},
		{LaptopKeyboardLayout, '7', false, 0, ""},
		{LaptopKeyboardLayout, keypadDivideSymbol, false, 0, ""},
	} {
		for _, browse := range []bool{false, true} {
			bindings, err := ResolveCommandBindings(tc.layout, browse, nil)
			if err != nil {
				t.Fatal(err)
			}
			router := NewCommandRouter([]uint32{insert}, bindings)
			if tc.cthulhu {
				router.Handle(insert, 118, tc.modifiers, true)
			}
			consumed, command := router.Handle(tc.symbol, 106, tc.modifiers, true)
			if command != tc.want || consumed != (tc.want != "") {
				t.Errorf("%+v browse %v: got %v %q", tc, browse, consumed, command)
			}
		}
	}
}

func TestCustomKeysTakePointerDefaults(t *testing.T) {
	for layout, keys := range map[KeyboardLayout]map[string]Command{
		DesktopKeyboardLayout: {"KP_Divide": PointerLeftClick, "KP_Multiply": PointerRightClick, "Cthulhu+KP_Divide": PointerMoveToItem},
		LaptopKeyboardLayout:  {"Cthulhu+7": PointerLeftClick, "Cthulhu+8": PointerRightClick, "Cthulhu+9": PointerMoveToItem},
	} {
		for key, displaced := range keys {
			for _, scope := range []string{"global", "browse"} {
				command := PresentTime
				if scope == "browse" {
					command = DocumentNextHeading
				}
				overrides := []BindingOverride{{Layout: layout, Scope: scope, Command: command, Keys: []string{key}}}
				if err := ValidateBindingOverrides(overrides); err != nil {
					t.Fatalf("%s in %s: %v", key, scope, err)
				}
				bindings, err := ResolveCommandBindings(layout, true, overrides)
				if err != nil {
					t.Fatal(err)
				}
				if chord, _ := ParseCommandChord(key); bindings[chord] != command {
					t.Fatalf("%s in %s = %q", key, scope, bindings[chord])
				}
				for _, row := range BindingRows(layout, overrides) {
					if row.Command == displaced && row.Keys != "" {
						t.Fatalf("%s still lists %q", displaced, row.Keys)
					}
				}
			}
			// Two explicit assignments of one key remain a conflict.
			if err := ValidateBindingOverrides([]BindingOverride{
				{Layout: layout, Scope: "global", Command: PresentTime, Keys: []string{key}},
				{Layout: layout, Scope: "global", Command: displaced, Keys: []string{key}},
			}); err == nil {
				t.Fatalf("%s accepted twice", key)
			}
		}
	}
}
