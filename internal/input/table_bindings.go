// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package input

// TableCellCommand reports the cell movement commands which share their browse
// mode shortcuts with tables outside browse mode.
func TableCellCommand(command Command) bool {
	switch command {
	case DocumentTableLeft, DocumentTableRight, DocumentTableUp, DocumentTableDown,
		DocumentTableFirst, DocumentTableLast:
		return true
	}
	return false
}

// ResolveTableBindings returns the ordinary bindings plus the cell movement
// shortcuts, for focus in a table outside browse mode. Customized browse
// shortcuts for these commands apply here too.
func ResolveTableBindings(layout KeyboardLayout, overrides []BindingOverride) (CommandBindings, error) {
	bindings, err := ResolveCommandBindings(layout, false, overrides)
	if err != nil {
		return nil, err
	}
	browse, err := ResolveCommandBindings(layout, true, overrides)
	if err != nil {
		return nil, err
	}
	for chord, command := range browse {
		if TableCellCommand(command) {
			bindings[chord] = command
		}
	}
	return bindings, nil
}
