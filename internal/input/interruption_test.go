package input

import "testing"

// The shared package owns the key lists; this checks Cthulhu's event adapter.
func TestSpeechInterruptionUsesPressedKeyNames(t *testing.T) {
	for _, name := range []string{"Control_L", "Return", "space", "Escape", "Up", "Left", "Shift_L", "Tab", "a", "F8"} {
		for _, pressed := range []bool{false, true} {
			for _, repeat := range []bool{false, true} {
				event := NewKeyEvent(42, pressed, name)
				event.Repeat = repeat
				common := name == "Control_L" || name == "Return" || name == "space" || name == "Escape" || name == "Up" || name == "Left"
				for mode, want := range map[string]bool{InterruptAllKeys: pressed && name != "Shift_L", InterruptCommonKeys: pressed && common,
					InterruptCustomKeys: pressed && (name == "Tab" || name == "F8")} {
					settings := InterruptionSettings{Mode: mode, Keys: []string{"Tab", "F8"}}
					if got := ShouldInterrupt(settings, event); got != want {
						t.Fatalf("mode=%s event=%+v: interrupt=%t, want %t", mode, event, got, want)
					}
				}
			}
		}
	}
	settings := InterruptionSettings{Mode: InterruptCustomKeys, Keys: []string{"Tab"}}
	if !ShouldInterrupt(settings, Event{Pressed: true, Name: "ISO_Left_Tab"}) {
		t.Fatal("Shift+Tab must match a recorded Tab")
	}
}
