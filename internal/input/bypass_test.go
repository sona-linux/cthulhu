package input

import "testing"

func TestBypassRetainsOnlyRecoveryCommand(t *testing.T) {
	for _, layout := range []KeyboardLayout{DesktopKeyboardLayout, LaptopKeyboardLayout} {
		bindings := BrowseCommandBindings(layout)
		chord := CommandChord{Symbol: 'z', CthulhuModifier: true}
		if bindings[chord] != ToggleCommandBypass {
			t.Fatal("missing default bypass shortcut")
		}
		filtered := BypassCommandBindings(bindings)
		if len(filtered) != 1 || filtered[chord] != ToggleCommandBypass {
			t.Fatalf("bypass bindings = %v", filtered)
		}
		delete(bindings, chord)
		custom := CommandChord{Symbol: 0xffc6}
		bindings[custom] = ToggleCommandBypass
		filtered = BypassCommandBindings(bindings)
		if len(filtered) != 1 || filtered[custom] != ToggleCommandBypass {
			t.Fatalf("custom bypass bindings = %v", filtered)
		}
		delete(bindings, custom)
		if BypassCommandBindings(bindings)[chord] != ToggleCommandBypass {
			t.Fatal("missing recovery after shortcut removal")
		}
	}
}
