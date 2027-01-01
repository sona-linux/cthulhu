// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"strings"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

func isFocusEvent(eventType string) bool {
	return eventType == atspi.FocusEvent || eventType == atspi.FocusedStateEvent || eventType == atspi.WindowActivatedEvent
}

func isMenuRole(role string) bool {
	return role == "menu" || role == "menu item" || role == "check menu item" || role == "radio menu item"
}

func isFocusGainEvent(event atspi.Event) bool {
	return event.Type == atspi.FocusEvent ||
		event.Type == atspi.WindowActivatedEvent ||
		(event.Type == atspi.FocusedStateEvent && event.Detail1 != 0)
}

func isStateChangeEvent(eventType string) bool {
	return strings.HasPrefix(eventType, "object:state-changed:") && eventType != atspi.FocusedStateEvent
}

func isValueChangeEvent(eventType string) bool {
	return eventType == atspi.ValueChangedEvent || eventType == atspi.AccessibleValueEvent
}

func isManagedDescendantEvent(eventType string) bool {
	return eventType == atspi.ActiveDescendantEvent || eventType == atspi.SelectionChangedEvent
}

func sameSelectionItem(source, current atspi.Snapshot) bool {
	return (source.Role == "tree item" || source.Role == "list item") &&
		source.ID() == current.ID() && source.Role == current.Role && source.Name == current.Name &&
		source.Selected == current.Selected && source.Expandable == current.Expandable && source.Expanded == current.Expanded
}

func sameManagedDescendant(source, current atspi.Snapshot) bool {
	return source.ID() == current.ID() && source.Role == current.Role &&
		source.Name == current.Name && source.TableRowText == current.TableRowText &&
		source.Selected == current.Selected && source.Expanded == current.Expanded &&
		source.Checked == current.Checked
}

func presentsReusedRow(source atspi.Snapshot) bool {
	return source.Role == "table row" || source.Role == "table cell" && source.GUITable
}

func isFocusCaretControl(role string) bool {
	switch role {
	case "button", "toggle button", "check box", "radio button", "combo box", "spin button", "tree item", "list item":
		return true
	default:
		return false
	}
}

func speaksTextChanges(snapshot atspi.Snapshot) bool {
	return snapshot.Role == "terminal" ||
		(snapshot.Editable && !snapshot.ReadOnly && snapshot.Role != "password text")
}

func belongsToFocusedEditor(source atspi.Snapshot, focus atspi.ObjectID) bool {
	return focus.Path != "" && (source.ID() == focus || focus.Valid() && source.Editable && !source.ReadOnly &&
		source.Role != "password text" && source.EditableRoot.Valid() && source.EditableRoot == focus &&
		source.BusName == focus.BusName)
}

// fillsUnfocusedField reports a text field which certainly has no focus. Parts
// of a larger editor are excluded: their editor holds focus for them.
func fillsUnfocusedField(source atspi.Snapshot) bool {
	if !source.StatesKnown || source.Focused || source.LiveRegion ||
		source.EditableRoot.Valid() && source.EditableRoot != source.ID() {
		return false
	}
	switch source.Role {
	case "text", "entry", "password text", "spin button":
		return true
	}
	return false
}

func isTextChangeEvent(eventType string) bool {
	return eventType == atspi.TextInsertedEvent || eventType == atspi.TextDeletedEvent
}
