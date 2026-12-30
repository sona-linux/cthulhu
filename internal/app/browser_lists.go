// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/review"
	commonui "git.stormux.org/storm/screenreader-common/internalui"
)

// maxBrowserListItems bounds a core document list; Tentacle forms keep their
// smaller protocol limit.
const maxBrowserListItems = 65536

type documentListSource interface {
	ListDocument(context.Context, review.DocumentTarget, int) (review.DocumentListSnapshot, error)
	SelectDocumentList(review.DocumentListSnapshot, int) error
}

func (ui *internalUI) browserListMessage(message string) {
	if ui.gate.Locked() || ui.gate.Suspended() {
		return
	}
	ui.speech.Enqueue(speechRequest{Text: message, Role: "system", Cause: "browser-list"})
	if ui.braille != nil {
		ui.braille.EnqueueMessage(message)
	}
}

func documentListTarget(binding input.DocumentListBinding) review.DocumentTarget {
	switch binding.Command {
	case input.DocumentListAnnotations:
		return review.DocumentAnnotation
	case input.DocumentListInternalFrames:
		return review.DocumentInternalFrame
	case input.DocumentListMath:
		return review.DocumentMath
	}
	target, _, _ := documentReviewCommand(binding.Next)
	return target
}

func (ui *internalUI) browserList(ctx context.Context, binding input.DocumentListBinding) (*commonui.Session, review.DocumentListSnapshot, error) {
	if ui.documents == nil {
		return nil, review.DocumentListSnapshot{}, review.ErrNoCurrent
	}
	list, err := ui.documents.ListDocument(ctx, documentListTarget(binding), binding.Level)
	if err != nil {
		return nil, list, err
	}
	if len(list.Entries) == 0 {
		return nil, list, nil
	}
	if len(list.Entries) > maxBrowserListItems {
		return nil, list, errors.New("too many list items")
	}
	items := browserListItems(list)
	title := browserListTitle(binding, len(items))
	session, err := newCoreSession(browserListForm(title, items, list.Selected))
	return session, list, err
}

func browserListTitle(binding input.DocumentListBinding, count int) string {
	if count == 1 {
		return binding.Title + ": 1 item found"
	}
	return fmt.Sprintf("%s: %d items found", binding.Title, count)
}

// browserListItems labels each entry; its choice ID is the entry's index.
func browserListItems(list review.DocumentListSnapshot) []commonui.Choice {
	items := make([]commonui.Choice, 0, len(list.Entries))
	for index, position := range list.Entries {
		snapshot := position.Snapshot
		label := position.Label
		if label == "" {
			label = snapshot.Name
		}
		if label == "" && snapshot.Role != "password text" {
			label = snapshot.Text
		}
		if label == "" {
			label = snapshot.Role
		}
		label = strings.Join(strings.FieldsFunc(label, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }), " ")
		// Keep the existing form label bound without splitting UTF-8.
		labelRunes := []rune(label)
		if len(labelRunes) > 225 {
			label = string(labelRunes[:225])
		}
		if label == "" {
			label = snapshot.Role
		}
		if snapshot.HeadingLevel > 0 {
			label += fmt.Sprintf(", heading level %d", snapshot.HeadingLevel)
		}
		if snapshot.Role == "check box" || snapshot.Role == "radio button" || snapshot.Role == "toggle button" {
			if snapshot.Checked {
				label += ", checked"
			} else {
				label += ", not checked"
			}
		}
		items = append(items, commonui.Choice{ID: strconv.Itoa(index), Label: label, Literal: true})
	}
	return items
}

// browserListForm is a single list whose selected row follows the reading
// caret. Activation returns the chosen entry's index as its ID.
func browserListForm(title string, items []commonui.Choice, selected int) commonui.Form {
	if selected < 0 || selected >= len(items) {
		selected = 0
	}
	return commonui.Form{Type: commonui.FlatForm, Title: title, Detailed: true, Tabs: []commonui.Tab{{ID: "list", Label: title, Controls: []commonui.Control{
		{ID: "items", Label: title, Kind: commonui.List, Choices: items, Selected: selected, SelectAction: true},
	}}}}
}
