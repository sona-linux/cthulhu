// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package tentaclewire

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	ui "git.stormux.org/storm/screenreader-common/internalui"
)

// Kind is a Tentacle form control. Its numeric JSON values are wire format.
type Kind uint8

const (
	List Kind = iota + 1
	Entry
	CheckBox
	Button
)

type FormItem struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Disabled bool   `json:"disabled,omitempty"`
}

type Element struct {
	ID        string     `json:"id"`
	Label     string     `json:"label"`
	Kind      Kind       `json:"kind"`
	Items     []FormItem `json:"items,omitempty"`
	Text      string     `json:"text,omitempty"`
	Checked   bool       `json:"checked,omitempty"`
	Disabled  bool       `json:"disabled,omitempty"`
	Required  bool       `json:"required,omitempty"`
	MaxLength int        `json:"max_length,omitempty"`
	// Secret is supported only on transient entries, never preference pages.
	Secret bool `json:"secret,omitempty"`
}

// Form is the flat form a Tentacle sends. The reader runs it as an
// internalui flat form whose single page is FormTab.
type Form struct {
	Title    string    `json:"title"`
	Elements []Element `json:"elements"`
}

type Value struct {
	Text     string `json:"text,omitempty"`
	Selected string `json:"selected,omitempty"`
	Checked  bool   `json:"checked,omitempty"`
}

// FormTab is the page ID of every converted Tentacle form; submitted
// internalui values are keyed FormTab + "." + element ID.
const FormTab = "form"

const maxFormText = 8192

// UnmarshalJSON keeps a malformed secret flag from silently becoming an
// ordinary entry (encoding/json otherwise accepts null for a boolean). The
// wire decoder separately rejects duplicate keys and bounds nesting/framing.
func (element *Element) UnmarshalJSON(data []byte) error {
	type plain Element
	var value plain
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for name, raw := range fields {
		if strings.EqualFold(name, "secret") {
			flag := string(bytes.TrimSpace(raw))
			if name != "secret" || flag != "true" && flag != "false" {
				return errors.New("secret must be a boolean")
			}
		}
	}
	*element = Element(value)
	return nil
}

// NewSession validates a Tentacle form against the external protocol limits
// and opens it. Its text is Tentacle-owned, so it is never translated.
func NewSession(form Form) (*ui.Session, error) {
	converted, err := uiForm(form, 256, 64)
	if err != nil {
		return nil, err
	}
	return ui.NewSession(converted, ui.Messages{})
}

// ValidatePreferences shares control validation with Tentacle forms, while
// allowing a native, scrolling page to contain several full voice editors.
func ValidatePreferences(form Form) error {
	for _, element := range form.Elements {
		if element.Secret {
			return errors.New("secret entries are not supported in preferences")
		}
	}
	converted, err := uiForm(form, 256, 256)
	if err == nil {
		_, err = ui.NewSession(converted, ui.Messages{})
	}
	return err
}

func uiForm(form Form, maxItems, maxElements int) (ui.Form, error) {
	if form.Title == "" || len(form.Title) > 1024 || len(form.Elements) == 0 || len(form.Elements) > maxElements {
		return ui.Form{}, fmt.Errorf("a titled form with 1 to %d controls is required", maxElements)
	}
	controls := make([]ui.Control, 0, len(form.Elements))
	ids := map[string]bool{}
	for _, element := range form.Elements {
		if element.ID == "" || len(element.ID) > 1024 || element.Label == "" || len(element.Label) > 1024 || ids[element.ID] || element.Kind < List || element.Kind > Button {
			return ui.Form{}, errors.New("controls need unique IDs, labels and supported kinds")
		}
		ids[element.ID] = true
		if element.Secret && element.Kind != Entry {
			return ui.Form{}, errors.New("only entries may be secret")
		}
		if element.MaxLength == 0 {
			element.MaxLength = maxFormText
		}
		if element.MaxLength < 1 || element.MaxLength > maxFormText || len([]rune(element.Text)) > element.MaxLength {
			return ui.Form{}, errors.New("invalid entry length")
		}
		if !utf8.ValidString(element.Text) || strings.ContainsFunc(element.Text, unicode.IsControl) {
			return ui.Form{}, errors.New("entries must contain single-line text")
		}
		if len(element.Items) > maxItems {
			return ui.Form{}, errors.New("too many list items")
		}
		control := ui.Control{ID: element.ID, Label: element.Label, Text: element.Text, Checked: element.Checked, Disabled: element.Disabled, Required: element.Required, Secret: element.Secret, MaxLength: element.MaxLength, Selected: -1, Action: element.ID}
		itemIDs := map[string]bool{}
		var choices []ui.Choice
		for index, item := range element.Items {
			if item.ID == "" || len(item.ID) > 1024 || item.Label == "" || len(item.Label) > 1024 || itemIDs[item.ID] {
				return ui.Form{}, errors.New("list items need unique IDs and labels")
			}
			itemIDs[item.ID] = true
			if control.Selected < 0 && !item.Disabled {
				control.Selected = index
			}
			choices = append(choices, ui.Choice{ID: item.ID, Label: item.Label, Literal: true, Disabled: item.Disabled})
		}
		switch element.Kind {
		case List:
			control.Kind, control.SelectAction, control.Choices = ui.List, true, choices
			if control.Selected < 0 {
				control.Disabled = true
			}
		case Entry:
			control.Kind = ui.Entry
		case CheckBox:
			control.Kind = ui.CheckBox
		case Button:
			control.Kind = ui.Button
		}
		controls = append(controls, control)
	}
	return ui.Form{Type: ui.FlatForm, Title: form.Title, Detailed: true, Tabs: []ui.Tab{{ID: FormTab, Label: form.Title, Controls: controls}}}, nil
}

// SubmissionValues converts a converted form's internalui values back to the
// Tentacle wire values, keyed by element ID. Entry values may hold secrets.
func SubmissionValues(controls map[string]ui.Control) map[string]Value {
	if controls == nil {
		return nil
	}
	values := make(map[string]Value, len(controls))
	for key, control := range controls {
		id, found := strings.CutPrefix(key, FormTab+".")
		if !found {
			continue
		}
		value := Value{Text: control.Text, Checked: control.Checked}
		if control.Kind == ui.List {
			value.Text = ""
			if control.Selected >= 0 && control.Selected < len(control.Choices) {
				value.Selected = control.Choices[control.Selected].ID
			}
		}
		values[id] = value
	}
	return values
}
