package input

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Tentacle bindings are runtime registrations, never persisted core overrides.
// The native input owner arbitrates them again whenever core settings change.
func ValidateTentacleBindings(bindings []BindingOverride) error {
	if len(bindings) > 16*32*4 {
		return fmt.Errorf("too many tentacle bindings")
	}
	for _, binding := range bindings {
		if binding.Application != "" && (!ValidApplication(binding.Application) || binding.Scope != "global") || !strings.HasPrefix(string(binding.Command), "tentacle/") || len(binding.Command) > 400 ||
			(binding.Layout != DesktopKeyboardLayout && binding.Layout != LaptopKeyboardLayout) ||
			(binding.Scope != "global" && binding.Scope != "browse") || len(binding.Keys) != 1 {
			return fmt.Errorf("invalid tentacle binding")
		}
		if _, err := ParseCommandChord(binding.Keys[0]); err != nil {
			return err
		}
	}
	return nil
}

// MergeTentacleBindings preserves core bindings and registration order. A
// conflicting suggestion stays unbound. Callers validate both inputs first.
func MergeTentacleBindings(core, suggestions []BindingOverride) []BindingOverride {
	result := CloneBindingOverrides(core)
	for _, layout := range []KeyboardLayout{DesktopKeyboardLayout, LaptopKeyboardLayout} {
		occupied, _ := ResolveCommandBindings(layout, true, core)
		applicationOccupied := ApplicationOccupiedBindings(layout, core)
		for _, suggestion := range suggestions {
			if suggestion.Layout != layout {
				continue
			}
			chord, _ := ParseCommandChord(suggestion.Keys[0])
			blocked := occupied[chord]
			if suggestion.Application != "" {
				blocked = applicationOccupied[chord]
			}
			if blocked != "" {
				continue
			}
			occupied[chord] = suggestion.Command
			applicationOccupied[chord] = suggestion.Command
			result = append(result, CloneBindingOverrides([]BindingOverride{suggestion})[0])
		}
	}
	return result
}

// ValidApplication accepts an exact WM_CLASS string, never a pattern or title.
func ValidApplication(value string) bool {
	if len(value) == 0 || len(value) > 127 || !utf8.ValidString(value) || strings.TrimSpace(value) == "" {
		return false
	}
	for _, r := range value {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// ApplicationBindings retains application shortcuts in temporary OCR review.
// The native owner checks the selector before admitting a physical chord.
func ApplicationBindings(bindings CommandBindings, layout KeyboardLayout, overrides []BindingOverride) CommandBindings {
	for _, binding := range overrides {
		if binding.Layout == layout && binding.Application != "" {
			for _, key := range binding.Keys {
				chord, _ := ParseCommandChord(key)
				bindings[chord] = binding.Command
			}
		}
	}
	return bindings
}

// ApplicationOccupiedBindings reserves global commands and explicit user
// assignments. Unmodified browser defaults apply outside the named application.
func ApplicationOccupiedBindings(layout KeyboardLayout, core []BindingOverride) CommandBindings {
	occupied, _ := ResolveCommandBindings(layout, false, core)
	for _, binding := range core {
		if binding.Layout == layout && binding.Scope == "browse" {
			for _, key := range binding.Keys {
				chord, _ := ParseCommandChord(key)
				occupied[chord] = binding.Command
			}
		}
	}
	return occupied
}
