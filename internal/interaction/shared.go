// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

// Package interaction preserves the reader API for the shared UI toolkit.
package interaction

import shared "git.stormux.org/storm/screenreader-common/interaction"
import ui "git.stormux.org/storm/screenreader-common/internalui"

type Kind = shared.Kind
type Item = shared.Item
type Element = shared.Element
type Form = shared.Form
type Key = shared.Key
type Event = shared.Event
type Presentation = shared.Presentation
type Effect = shared.Effect
type Value = shared.Value
type Session = shared.Session
type GridTab = shared.GridTab

const (
	List      = shared.List
	Entry     = shared.Entry
	CheckBox  = shared.CheckBox
	Button    = shared.Button
	Text      = shared.Text
	Up        = shared.Up
	Down      = shared.Down
	Left      = shared.Left
	Right     = shared.Right
	Home      = shared.Home
	End       = shared.End
	PageUp    = shared.PageUp
	PageDown  = shared.PageDown
	Tab       = shared.Tab
	Enter     = shared.Enter
	Escape    = shared.Escape
	Backspace = shared.Backspace
	Delete    = shared.Delete
)

func NewSession(form Form) (*Session, error) { return shared.NewSession(form) }
func ValidatePreferences(form Form) error    { return shared.ValidatePreferences(form) }
func NewNavigationSession(title string, items []Item, selected int) (*Session, error) {
	return shared.NewNavigationSession(title, items, selected)
}
func NewGridSession(title string, tabs []GridTab, columns int, checkbox Element) (*Session, error) {
	return shared.NewGridSession(title, tabs, columns, checkbox)
}

func NewUnifiedSession(form ui.Form, messages ui.Messages) (*Session, error) {
	return shared.NewUnifiedSession(form, messages)
}
