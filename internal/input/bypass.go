package input

// BypassCommandBindings leaves only the command which restores reader keys.
// Keep a recovery shortcut if preferences remove it during an active bypass.
func BypassCommandBindings(bindings CommandBindings) CommandBindings {
	result := make(CommandBindings)
	for chord, command := range bindings {
		if command == ToggleCommandBypass {
			result[chord] = command
		}
	}
	if len(result) == 0 {
		result[CommandChord{Symbol: 'z', CthulhuModifier: true}] = ToggleCommandBypass
	}
	return result
}
