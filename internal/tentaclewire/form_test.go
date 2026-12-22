// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package tentaclewire

import (
	"strconv"
	"strings"
	"testing"

	ui "git.stormux.org/storm/screenreader-common/internalui"
)

func TestFormKeepsExternalListLimit(t *testing.T) {
	items := make([]FormItem, 300)
	for index := range items {
		items[index] = FormItem{ID: strconv.Itoa(index), Label: "Example item"}
	}
	if _, err := NewSession(Form{Title: "External form", Elements: []Element{{ID: "items", Label: "Items", Kind: List, Items: items}}}); err == nil {
		t.Fatal("external form exceeded its protocol limit")
	}
	if _, err := NewSession(Form{Title: "External form", Elements: []Element{{ID: "items", Label: "Items", Kind: List, Items: items[:256]}}}); err != nil {
		t.Fatal(err)
	}
}

func TestFormListSelectionAndIndependentSessions(t *testing.T) {
	form := Form{Title: "Actions", Elements: []Element{{ID: "actions", Label: "Actions", Kind: List, Items: []FormItem{{ID: "skip", Label: "Unavailable", Disabled: true}, {ID: "click", Label: "Click"}, {ID: "press", Label: "Press"}}}}}
	first, err := NewSession(form)
	if err != nil {
		t.Fatal(err)
	}
	second, _ := NewSession(form)
	if opening := first.Open(); opening != "Actions. Click" {
		t.Fatalf("opening speech = %q", opening)
	}
	if moved := first.Handle(ui.Key{Name: "down"}).Speech; moved != "Press" {
		t.Fatalf("option speech = %q", moved)
	}
	if effect := first.Handle(ui.Key{Name: "enter"}); effect.Action != "press" {
		t.Fatalf("selection = %+v", effect)
	}
	if second.Handle(ui.Key{Name: "enter"}).Action != "click" {
		t.Fatal("sessions share state")
	}
	form.Elements[0].Items[1].Label = "Changed"
	if !strings.Contains(second.Presentation().Speech, "Click") {
		t.Fatal("caller mutation changed session")
	}
}

func TestFormListLabelOnlyBesideOtherControls(t *testing.T) {
	menu, err := NewSession(Form{Title: "Wormhole Menu", Elements: []Element{{ID: "choices", Label: "Options", Kind: List, Items: []FormItem{{ID: "send", Label: "Send focused item"}, {ID: "receive", Label: "Receive file"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if opening := menu.Open(); opening != "Wormhole Menu. Send focused item" {
		t.Fatalf("custom title = %q", opening)
	}
	menu.Handle(ui.Key{Name: "down"})
	if focus := menu.Handle(ui.Key{Name: "tab"}).Speech; focus != "Receive file" {
		t.Fatalf("menu repeated its label on Tab: %q", focus)
	}
	form, _ := NewSession(Form{Title: "Example", Elements: []Element{{ID: "code", Label: "Code", Kind: Entry}, {ID: "method", Label: "Method", Kind: List, Items: []FormItem{{ID: "send", Label: "Send"}}}}})
	if focus := form.Handle(ui.Key{Name: "tab"}).Speech; focus != "Method. Send" {
		t.Fatalf("form list lost its field label: %q", focus)
	}
}

func TestInvalidForms(t *testing.T) {
	for name, form := range map[string]Form{
		"empty":           {},
		"list of nothing": {Title: "Empty", Elements: []Element{{ID: "list", Label: "List", Kind: List}}},
		"duplicate IDs":   {Title: "Duplicate", Elements: []Element{{ID: "same", Label: "First", Kind: Button}, {ID: "same", Label: "Second", Kind: Entry}}},
		"unknown kind":    {Title: "Kind", Elements: []Element{{ID: "x", Label: "X", Kind: File + 1}}},
		"multiline text":  {Title: "Text", Elements: []Element{{ID: "x", Label: "X", Kind: Entry, Text: "a\nb"}}},
		"text over limit": {Title: "Text", Elements: []Element{{ID: "x", Label: "X", Kind: Entry, Text: "toolong", MaxLength: 3}}},
		"duplicate items": {Title: "Items", Elements: []Element{{ID: "x", Label: "X", Kind: List, Items: []FormItem{{ID: "a", Label: "A"}, {ID: "a", Label: "B"}}}}},
		"secret checkbox": {Title: "Secret", Elements: []Element{{ID: "x", Label: "X", Kind: CheckBox, Secret: true}}},
		"nothing enabled": {Title: "Disabled", Elements: []Element{{ID: "x", Label: "X", Kind: Button, Disabled: true}}},
		"too many controls": func() Form {
			form := Form{Title: "Many"}
			for index := range 65 {
				form.Elements = append(form.Elements, Element{ID: strconv.Itoa(index), Label: "Button", Kind: Button})
			}
			return form
		}(),
	} {
		if _, err := NewSession(form); err == nil {
			t.Fatalf("accepted invalid form: %s", name)
		}
	}
}

func TestPreferencesRejectSecretsAndAllowLargerPages(t *testing.T) {
	secret := Form{Title: "Connection", Elements: []Element{{ID: "key", Label: "Channel key", Kind: Entry, Secret: true}}}
	if _, err := NewSession(secret); err != nil {
		t.Fatal(err)
	}
	if err := ValidatePreferences(secret); err == nil {
		t.Fatal("secret accepted in persistent preferences")
	}
}

func TestSubmissionValuesFollowWireShape(t *testing.T) {
	session, err := NewSession(Form{Title: "Receive", Elements: []Element{
		{ID: "code", Label: "Code", Kind: Entry, Required: true},
		{ID: "method", Label: "Method", Kind: List, Items: []FormItem{{ID: "send", Label: "Send"}, {ID: "receive", Label: "Receive"}}},
		{ID: "keep", Label: "Keep", Kind: CheckBox},
		{ID: "submit", Label: "Receive", Kind: Button},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if effect := session.Handle(ui.Key{Name: "tab"}); effect.Speech != "Method. Send" {
		t.Fatalf("list arrival = %q", effect.Speech)
	}
	session.Handle(ui.Key{Name: "tab", Shift: true})
	session.Insert("7-alpha")
	session.Handle(ui.Key{Name: "tab"})
	session.Handle(ui.Key{Text: "r"})
	session.Handle(ui.Key{Name: "tab"})
	session.Handle(ui.Key{Name: "space", Text: " "})
	session.Handle(ui.Key{Name: "tab"})
	if effect := session.Handle(ui.Key{Name: "enter"}); effect.Action != "submit" {
		t.Fatalf("submit = %+v", effect)
	}
	got := SubmissionValues(session.Values())
	want := map[string]Value{"code": {Text: "7-alpha"}, "method": {Selected: "receive"}, "keep": {Checked: true}, "submit": {}}
	if len(got) != len(want) {
		t.Fatalf("values = %+v", got)
	}
	for id, value := range want {
		if got[id] != value {
			t.Fatalf("%s = %+v, want %+v", id, got[id], value)
		}
	}
	if SubmissionValues(nil) != nil {
		t.Fatal("missing controls became an empty submission")
	}
}

func TestEditorAndFileControls(t *testing.T) {
	form := Form{Title: "Ask", Elements: []Element{
		{ID: "prompt", Label: "Prompt", Kind: Editor, Text: "line one\n\tline two"},
		{ID: "file1", Label: "Attach file 1", Kind: File, Filters: []FileFilter{{Label: "Images", Patterns: []string{"*.png", "*.jpg"}}}},
		{ID: "send", Label: "Send", Kind: Button},
	}}
	session, err := NewSession(form)
	if err != nil {
		t.Fatal(err)
	}
	session.Handle(ui.Key{Name: "end", Ctrl: true})
	if result := session.Handle(ui.Key{Name: "enter"}); result.Action != "" {
		t.Fatalf("Enter in an editor submitted the form: %+v", result)
	}
	if result := session.Handle(ui.Key{Name: "enter", Ctrl: true}); result.Action != "prompt" {
		t.Fatalf("Ctrl+Enter did not submit with the editor's ID: %+v", result)
	}
	values := SubmissionValues(session.Values())
	if values["prompt"].Text != "line one\n\tline two\n" || values["file1"].Text != "" {
		t.Fatalf("values = %+v", values)
	}
	if !strings.Contains(session.Handle(ui.Key{Name: "tab"}).Speech, "Attach file 1") {
		t.Fatal("Tab did not leave the editor")
	}
}

func TestEditorAndFileLimits(t *testing.T) {
	long := strings.Repeat("a", maxEditorText+1)
	bad := []Element{
		{ID: "e", Label: "Editor", Kind: Editor, MaxLength: maxEditorText + 1},
		{ID: "e", Label: "Editor", Kind: Editor, Text: long},
		{ID: "e", Label: "Editor", Kind: Editor, Text: "bell\a"},
		{ID: "e", Label: "Entry", Kind: Entry, Text: "two\nlines"},
		{ID: "f", Label: "File", Kind: File, Text: "a\nb"},
		{ID: "e", Label: "Editor", Kind: Editor, Secret: true},
		{ID: "e", Label: "Entry", Kind: Entry, Filters: []FileFilter{{Label: "PDF", Patterns: []string{"*.pdf"}}}},
		{ID: "f", Label: "File", Kind: File, Filters: []FileFilter{{Label: "PDF"}}},
		{ID: "f", Label: "File", Kind: File, Filters: []FileFilter{{Label: "PDF", Patterns: []string{"docs/*.pdf"}}}},
		{ID: "f", Label: "File", Kind: File, Filters: []FileFilter{{Label: "PDF", Patterns: []string{"[.pdf"}}}},
		{ID: "f", Label: "File", Kind: File, Filters: make([]FileFilter, maxFilters+1)},
		{ID: "x", Label: "Unknown", Kind: File + 1},
	}
	for _, element := range bad {
		if _, err := NewSession(Form{Title: "Form", Elements: []Element{element}}); err == nil {
			t.Fatalf("accepted %+v", element)
		}
	}
	if _, err := NewSession(Form{Title: "Form", Elements: []Element{{ID: "e", Label: "Editor", Kind: Editor, Text: long[:maxEditorText]}}}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []Kind{Editor, File} {
		if err := ValidatePreferences(Form{Title: "Page", Elements: []Element{{ID: "e", Label: "Control", Kind: kind}}}); err == nil {
			t.Fatalf("preferences accepted kind %d", kind)
		}
	}
}

func TestFileFiltersDecodeStrictly(t *testing.T) {
	var element Element
	if err := element.UnmarshalJSON([]byte(`{"id":"f","label":"File","kind":6,"filters":[{"label":"PDF","patterns":["*.pdf"]}]}`)); err != nil || len(element.Filters) != 1 || element.Filters[0].Patterns[0] != "*.pdf" {
		t.Fatalf("decode: %+v %v", element, err)
	}
}
