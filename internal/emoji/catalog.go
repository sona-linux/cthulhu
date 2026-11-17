// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

// Package emoji builds Cthulhu's picker form from the shared catalog.
package emoji

import (
	commonemoji "git.stormux.org/storm/screenreader-common/emoji"
	ui "git.stormux.org/storm/screenreader-common/internalui"
)

const (
	MenuTitle = "Emoji Menu"
	// SelectAction is the grid's activation; the focused grid holds the choice.
	SelectAction = "select-grid-item"
	gridID       = "grid"
	copyID       = "copy"
)

// Form is a private picker with independent category searches. Every tab has
// its own copy checkbox; SyncCopy keeps them in step.
func Form(copyChecked bool) ui.Form {
	form := ui.Form{Type: ui.TabForm, Title: MenuTitle, Detailed: true}
	for _, tab := range commonemoji.PickerTabs() {
		choices := make([]ui.Choice, len(tab.Entries))
		for index, entry := range tab.Entries {
			choices[index] = ui.Choice{ID: entry.ID, Label: entry.Label, Literal: true}
		}
		form.Tabs = append(form.Tabs, ui.Tab{ID: tab.ID, Label: tab.Label, Controls: []ui.Control{
			{ID: gridID, Label: "Grid", Kind: ui.Grid, Choices: choices, Columns: commonemoji.PickerColumns, Action: SelectAction},
			{ID: copyID, Label: "Copy selected emoji to clipboard", Kind: ui.CheckBox, Checked: copyChecked},
		}})
	}
	return form
}

// NewSession opens the picker. Emoji names come from the shared catalog and
// are not translated.
func NewSession(copyChecked bool) (*ui.Session, error) {
	return ui.NewSession(Form(copyChecked), ui.Messages{})
}

// SyncCopy mirrors a change to the focused copy checkbox onto every tab.
func SyncCopy(session *ui.Session) {
	if control, ok := session.FocusedControl(); ok && control.ID == copyID {
		session.SetChecked(copyID, control.Checked)
	}
}

// CopyChecked reports the copy choice; ok is false once the session closes.
func CopyChecked(session *ui.Session) (checked, ok bool) {
	for _, control := range session.Values() {
		if control.ID == copyID {
			return control.Checked, true
		}
	}
	return false, false
}

// Selection returns the focused grid's emoji and its name.
func Selection(session *ui.Session) (id, label string, ok bool) {
	control, focused := session.FocusedControl()
	if !focused || control.ID != gridID || control.Selected < 0 || control.Selected >= len(control.Choices) {
		return "", "", false
	}
	choice := control.Choices[control.Selected]
	return choice.ID, choice.Label, true
}
