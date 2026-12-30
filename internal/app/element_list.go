// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/review"
	commonui "git.stormux.org/storm/screenreader-common/internalui"
)

const (
	elementTab          = "elements"
	elementItems        = "items"
	elementFilter       = "filter"
	elementKindBox      = "kind"
	elementFilterAction = "filter"
)

// elementList is the state behind the element list form. The form shows only
// the entries matching the filter; items keeps them all.
type elementList struct {
	list   review.DocumentListSnapshot
	items  []commonui.Choice
	kind   int
	filter string
}

// elementKinds are the choices of the kind box, most used first. Heading
// levels are left out: the filter finds "level 2" in the item labels.
func elementKinds() []input.DocumentListBinding {
	common := []input.Command{input.DocumentListLinks, input.DocumentListHeadings, input.DocumentListFormFields,
		input.DocumentListButtons, input.DocumentListLandmarks}
	kinds := make([]input.DocumentListBinding, 0, 32)
	for _, command := range common {
		if binding, ok := input.LookupDocumentList(command); ok {
			kinds = append(kinds, binding)
		}
	}
	for _, binding := range input.DocumentListBindings() {
		listed := binding.Level != 0
		for _, command := range common {
			listed = listed || binding.Command == command
		}
		if !listed {
			kinds = append(kinds, binding)
		}
	}
	return kinds
}

func elementListForm(kind int) commonui.Form {
	kinds := elementKinds()
	choices := make([]commonui.Choice, len(kinds))
	for index, binding := range kinds {
		choices[index] = commonui.Choice{ID: strconv.Itoa(index), Label: binding.Title}
	}
	return commonui.Form{Type: commonui.FlatForm, Title: i18n.T("Element list"), Detailed: true, Tabs: []commonui.Tab{{ID: elementTab, Label: i18n.T("Element list"), Controls: []commonui.Control{
		// The toolkit rejects an empty list, so entries replace this one.
		{ID: elementItems, Label: i18n.T("Items"), Kind: commonui.List, Choices: []commonui.Choice{{ID: "0", Label: "0", Literal: true}}, SelectAction: true},
		{ID: elementFilter, Label: i18n.T("Filter"), Kind: commonui.Entry, Action: elementFilterAction},
		{ID: elementKindBox, Label: i18n.T("Element type"), Kind: commonui.ComboBox, Choices: choices, Selected: kind},
	}}}}
}

func (ui *internalUI) openElementList(ctx context.Context, kind int) (*elementList, *commonui.Session, error) {
	elements := &elementList{kind: kind}
	if err := ui.loadElements(ctx, elements); err != nil {
		return nil, nil, err
	}
	session, err := newCoreSession(elementListForm(kind))
	if err != nil {
		return nil, nil, err
	}
	elements.show(session)
	return elements, session, nil
}

func (ui *internalUI) loadElements(ctx context.Context, elements *elementList) error {
	elements.list, elements.items = review.DocumentListSnapshot{}, nil
	if ui.documents == nil {
		return review.ErrNoCurrent
	}
	list, err := ui.documents.ListDocument(ctx, documentListTarget(elementKinds()[elements.kind]), 0)
	if err != nil {
		return err
	}
	if len(list.Entries) > maxBrowserListItems {
		return errors.New("too many list items")
	}
	elements.list, elements.items = list, browserListItems(list)
	return nil
}

// show puts the matching entries in the form. The current row stays selected
// while it matches; otherwise the row at the reading caret, then the first.
func (elements *elementList) show(session *commonui.Session, keep ...string) {
	filter := strings.ToLower(strings.TrimSpace(elements.filter))
	selected := strconv.Itoa(elements.list.Selected)
	var shown []commonui.Choice
	for _, item := range elements.items {
		if strings.Contains(strings.ToLower(item.Label), filter) {
			shown = append(shown, item)
			if len(keep) != 0 && item.ID == keep[0] {
				selected = item.ID
			}
		}
	}
	session.ReplaceChoices(elementTab, elementItems, shown, selected)
}

func (elements *elementList) shown(session *commonui.Session) commonui.Control {
	return session.Values()[elementTab+"."+elementItems]
}

// selected is the ID of the chosen entry, or empty when nothing matches.
func (elements *elementList) selected(session *commonui.Session) string {
	control := elements.shown(session)
	if control.Selected < 0 || control.Selected >= len(control.Choices) {
		return ""
	}
	return control.Choices[control.Selected].ID
}

// summary names the element type, how many are shown, and the chosen one.
func (elements *elementList) summary(session *commonui.Session) string {
	control := elements.shown(session)
	text := browserListTitle(elementKinds()[elements.kind], len(control.Choices))
	if control.Selected >= 0 && control.Selected < len(control.Choices) {
		text += ". " + control.Choices[control.Selected].Label
	}
	return text
}

// updateElementList follows a key that changed the filter or element type.
func (ui *internalUI) updateElementList(ctx context.Context, elements *elementList, session *commonui.Session, effect commonui.Result) commonui.Result {
	values := session.Values()
	kind, filter := values[elementTab+"."+elementKindBox].Selected, values[elementTab+"."+elementFilter].Text
	if kind != elements.kind && kind >= 0 && kind < len(elementKinds()) {
		elements.kind = kind
		err := ui.loadElements(ctx, elements)
		elements.show(session)
		effect.Speech = elements.summary(session)
		if err != nil {
			effect.Speech = elementListFailure(err)
		}
		return effect
	}
	if filter != elements.filter {
		current := elements.selected(session)
		elements.filter = filter
		elements.show(session, current)
		count := len(elements.shown(session).Choices)
		found := i18n.NFormat("{0} item", "{0} items", count, strconv.Itoa(count))
		// Typing echo comes first, as in any other entry.
		if effect.Speech != "" {
			found = effect.Speech + ". " + found
		}
		effect.Speech = found
		if effect.Braille == "" {
			// With typing echo off the entry reported nothing to display.
			output := session.Presentation()
			effect.Braille, effect.Cursor = output.Braille, output.Cursor
		}
	}
	return effect
}

func elementListFailure(err error) string {
	if errors.Is(err, atspi.ErrNotInDocument) || errors.Is(err, review.ErrNoCurrent) {
		return i18n.T("Not in web document content.")
	}
	return i18n.T("Browser list unavailable")
}
