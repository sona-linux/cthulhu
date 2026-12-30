// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

/*
#include "adapter_native.h"
*/
import "C"

import (
	"context"
	"errors"
	"strings"
)

// ErrNoSelection means neither the focus nor its document has selected text.
var ErrNoSelection = errors.New("no selected text")

const (
	maxSelectedCharacters = 1 << 16
	maxSelectedObjects    = 4096
)

// ReadSelectedText returns the text selected in the focused object, or across
// the page or paragraphs around it. Password fields never contribute.
func (adapter *Adapter) ReadSelectedText(ctx context.Context, focus ObjectID) (string, error) {
	result, err := adapter.documentOperation(ctx, treeCaptureRequest{readSelection: true, reviewFocus: focus})
	return result.text, err
}

// selectedText collects one bounded reading of a selection.
type selectedText struct {
	ctx        context.Context
	text       strings.Builder
	characters int
	objects    int
}

func (adapter *Adapter) readNativeSelectedText(ctx context.Context, focus ObjectID) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	source, _, err := adapter.nativeActionSource(focus)
	if err != nil {
		return "", err
	}
	read := func(collect func(*selectedText)) string {
		selection := &selectedText{ctx: ctx, characters: maxSelectedCharacters, objects: maxSelectedObjects}
		collect(selection)
		return selection.text.String()
	}
	own := func() string {
		return read(func(selection *selectedText) { selection.object(source) })
	}
	var text string
	document := C.cthulhu_document_ancestor(source)
	if document != nil {
		defer C.g_object_unref(C.gpointer(document))
		page := func() string {
			return read(func(selection *selectedText) { selection.object(document) })
		}
		// A page selection can cover far more than the focused link. An
		// edit field has its own selection, separate from the page's.
		first, second := page, own
		if nativeEditable(source) {
			first, second = own, page
		}
		if text = first(); text == "" {
			text = second()
		}
	} else {
		text = read(func(selection *selectedText) { selection.paragraphs(source) })
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if text == "" {
		if cells := adapter.selectedSheetCells(ctx, source); cells != nil {
			return "", cells
		}
		return "", ErrNoSelection
	}
	return text, nil
}

func nativeEditable(source *C.AtspiAccessible) bool {
	states := C.atspi_accessible_get_state_set(source)
	if states == nil {
		return false
	}
	defer C.g_object_unref(C.gpointer(states))
	return C.atspi_state_set_contains(states, C.ATSPI_STATE_EDITABLE) != 0
}

// paragraphs joins neighbors sharing the selection. LibreOffice reports each
// paragraph's own part, and focus rests in only one of them. Other controls
// keep unrelated selections of their own, so they never look at neighbors.
func (selection *selectedText) paragraphs(source *C.AtspiAccessible) {
	role := C.atspi_accessible_get_role(source, nil)
	parent := C.atspi_accessible_get_parent(source, nil)
	if parent == nil || role != C.ATSPI_ROLE_PARAGRAPH && role != C.ATSPI_ROLE_HEADING {
		if parent != nil {
			C.g_object_unref(C.gpointer(parent))
		}
		selection.object(source)
		return
	}
	defer C.g_object_unref(C.gpointer(parent))
	index := int(C.atspi_accessible_get_index_in_parent(source, nil))
	count := int(C.atspi_accessible_get_child_count(parent, nil))
	selected := func(position int) bool {
		if position < 0 || position >= count || selection.ctx.Err() != nil {
			return false
		}
		child := C.atspi_accessible_get_child_at_index(parent, C.gint(position), nil)
		if child == nil {
			return false
		}
		defer C.g_object_unref(C.gpointer(child))
		return len(nativeSelectionRanges(child)) != 0
	}
	first := index
	for index-first < maxSelectedObjects && selected(first-1) {
		first--
	}
	for position := first; position == index || selected(position); position++ {
		child := C.atspi_accessible_get_child_at_index(parent, C.gint(position), nil)
		if child == nil {
			break
		}
		selection.object(child)
		selection.breakLine()
		C.g_object_unref(C.gpointer(child))
		if selection.finished() {
			break
		}
	}
}

func (selection *selectedText) finished() bool {
	return selection.characters <= 0 || selection.objects <= 0 || selection.ctx.Err() != nil
}

func (selection *selectedText) breakLine() {
	if text := selection.text.String(); text != "" && !strings.HasSuffix(text, "\n") {
		selection.text.WriteByte('\n')
	}
}

// object adds an object's selected ranges and reports whether it had any.
func (selection *selectedText) object(source *C.AtspiAccessible) bool {
	if selection.finished() || C.atspi_accessible_get_role(source, nil) == C.ATSPI_ROLE_PASSWORD_TEXT {
		return false
	}
	ranges := nativeSelectionRanges(source)
	for index, item := range ranges {
		if index > 0 {
			selection.breakLine()
		}
		selection.span(source, item[0], item[1])
	}
	return len(ranges) != 0
}

// span adds text between two offsets. A page holds its links and blocks as
// single placeholder characters: each one reports its own part of the
// selection. One without a part is included only when the selection continues
// on both sides of it, since an edge can stop just before its content.
func (selection *selectedText) span(source *C.AtspiAccessible, start, end int) {
	if selection.finished() {
		return
	}
	selection.objects--
	text := C.atspi_accessible_get_text_iface(source)
	if text == nil {
		return
	}
	content := C.atspi_text_get_text(text, C.gint(start), C.gint(min(end, start+selection.characters)), nil)
	C.g_object_unref(C.gpointer(text))
	if content == nil {
		return
	}
	value := strings.ToValidUTF8(C.GoString(content), "�")
	C.g_free(C.gpointer(content))
	offset := start
	for _, character := range value {
		if selection.finished() {
			return
		}
		position := offset
		offset++
		if character != '\ufffc' {
			selection.text.WriteRune(character)
			selection.characters--
			continue
		}
		child := nativeEmbeddedObject(source, position)
		if child == nil {
			continue
		}
		block := nativeBlockRole(C.atspi_accessible_get_role(child, nil))
		if block {
			selection.breakLine()
		}
		if !selection.object(child) && position > start && position < end-1 {
			selection.whole(child)
		}
		if block {
			selection.breakLine()
		}
		C.g_object_unref(C.gpointer(child))
	}
}

func (selection *selectedText) whole(source *C.AtspiAccessible) {
	if C.atspi_accessible_get_role(source, nil) == C.ATSPI_ROLE_PASSWORD_TEXT {
		return
	}
	text := C.atspi_accessible_get_text_iface(source)
	if text == nil {
		return
	}
	count := int(C.atspi_text_get_character_count(text, nil))
	C.g_object_unref(C.gpointer(text))
	if count > 0 {
		selection.span(source, 0, count)
	}
}

func nativeBlockRole(role C.AtspiRole) bool {
	switch role {
	case C.ATSPI_ROLE_LINK, C.ATSPI_ROLE_STATIC, C.ATSPI_ROLE_LABEL, C.ATSPI_ROLE_TEXT, C.ATSPI_ROLE_IMAGE,
		C.ATSPI_ROLE_PUSH_BUTTON, C.ATSPI_ROLE_SUBSCRIPT, C.ATSPI_ROLE_SUPERSCRIPT:
		return false
	}
	return true
}

func nativeSelectionRanges(source *C.AtspiAccessible) [][2]int {
	text := C.atspi_accessible_get_text_iface(source)
	if text == nil {
		return nil
	}
	defer C.g_object_unref(C.gpointer(text))
	count := min(int(C.atspi_text_get_n_selections(text, nil)), maxTextSelections)
	var ranges [][2]int
	for index := 0; index < count; index++ {
		item := C.atspi_text_get_selection(text, C.gint(index), nil)
		if item == nil {
			break
		}
		start, end := int(item.start_offset), int(item.end_offset)
		C.g_free(C.gpointer(item))
		if start >= 0 && end > start {
			ranges = append(ranges, [2]int{start, end})
		}
	}
	return ranges
}

// nativeEmbeddedObject returns a new reference to the object a placeholder
// character stands for, or nil.
func nativeEmbeddedObject(source *C.AtspiAccessible, offset int) *C.AtspiAccessible {
	link := nativeHyperlinkAt(source, offset)
	if link == nil {
		return nil
	}
	defer C.g_object_unref(C.gpointer(link))
	return C.atspi_hyperlink_get_object(link, 0, nil)
}

// nativeHyperlinkAt returns a new reference to the hyperlink at an offset.
func nativeHyperlinkAt(source *C.AtspiAccessible, offset int) *C.AtspiHyperlink {
	hypertext := C.atspi_accessible_get_hypertext_iface(source)
	if hypertext == nil {
		return nil
	}
	defer C.g_object_unref(C.gpointer(hypertext))
	index := C.atspi_hypertext_get_link_index(hypertext, C.gint(offset), nil)
	if index < 0 {
		return nil
	}
	return C.atspi_hypertext_get_link(hypertext, index, nil)
}
