// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package input

import (
	"testing"
	"time"
)

func TestWithoutSingleLettersLeavesOnlyCharacterKeysToThePage(t *testing.T) {
	for _, layout := range []KeyboardLayout{DesktopKeyboardLayout, LaptopKeyboardLayout} {
		saved := []BindingOverride{
			{Layout: layout, Scope: "browse", Command: DocumentNextHeading, Keys: []string{"h", "Ctrl+Alt+H"}},
			{Layout: layout, Scope: "browse", Command: DocumentNextLink, Keys: []string{"n"}},
		}
		if err := ValidateBindingOverrides(saved); err != nil {
			t.Fatal(err)
		}
		filtered := WithoutSingleLetters(layout, saved)
		if err := ValidateBindingOverrides(filtered); err != nil {
			t.Fatal(err)
		}
		before, err := ResolveCommandBindings(layout, true, saved)
		if err != nil {
			t.Fatal(err)
		}
		after, err := ResolveCommandBindings(layout, true, filtered)
		if err != nil {
			t.Fatal(err)
		}
		for chord, command := range before {
			single := !chord.CthulhuModifier && chord.Modifiers&^1 == 0 && chord.Symbol > ' ' && chord.Symbol < 0x7f
			if got := after[chord]; single && got != "" || !single && got != command {
				t.Errorf("layout %d %s: %q, was %q", layout, FormatCommandChord(chord), got, command)
			}
		}
		if after[CommandChord{Symbol: 'h', Modifiers: 4 | 8}] != DocumentNextHeading {
			t.Error("custom modified shortcut was removed")
		}
		if len(saved) != 2 || len(saved[0].Keys) != 2 {
			t.Error("saved shortcuts were changed")
		}
	}
}

func TestReaderCommandsYieldToSavedShortcuts(t *testing.T) {
	for _, layout := range []KeyboardLayout{DesktopKeyboardLayout, LaptopKeyboardLayout} {
		saved := []BindingOverride{
			{Layout: layout, Scope: "global", Command: Quit, Keys: []string{"Cthulhu+R"}},
			{Layout: layout, Scope: "browse", Command: DocumentNextLink, Keys: []string{`\`}},
		}
		if err := ValidateBindingOverrides(saved); err != nil {
			t.Fatalf("existing shortcuts were rejected: %v", err)
		}
		bindings, err := ResolveCommandBindings(layout, true, saved)
		if err != nil {
			t.Fatal(err)
		}
		if bindings[CommandChord{Symbol: 'r', CthulhuModifier: true}] != Quit || bindings[CommandChord{Symbol: '\\'}] != DocumentNextLink {
			t.Fatal("new default replaced a saved shortcut")
		}
	}
}

func TestRepeatSpeechTwiceCopies(t *testing.T) {
	router := NewCommandRouter([]uint32{0xff63}, DefaultCommandBindings(DesktopKeyboardLayout))
	now := time.Unix(100, 0)
	router.now = func() time.Time { return now }
	router.Handle(0xff63, 118, 0, true)
	press := func(want Command) {
		t.Helper()
		if consumed, got := router.Handle('r', 27, 0, true); !consumed || got != want {
			t.Fatalf("consumed=%v command=%s want=%s", consumed, got, want)
		}
		router.Handle('r', 27, 0, false)
	}
	press(RepeatSpeech)
	press(CopyLastSpeech)
	press(RepeatSpeech)
	now = now.Add(time.Second)
	press(RepeatSpeech)
}
