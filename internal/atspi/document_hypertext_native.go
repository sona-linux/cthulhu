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
	"crypto/sha256"
	"unicode/utf8"
)

// Capture only single-character embedded children. Chromium's ordinary text
// descendants share their parent's offset domain and need no extra ranges.
// Require every child to occupy one placeholder, avoiding duplicate text from
// containers which also expose their plain text through static children.
// All handles stay on the GLib owner and are released before returning.
func nativeTextChildren(ctx context.Context, source *C.AtspiAccessible, count int, children []ObjectID) []TextChild {
	if count <= 0 || len(children) == 0 {
		return nil
	}
	if links := int(C.cthulhu_answer_link_count(source)); links >= 0 {
		if links != len(children) {
			return nil
		}
		if result, ok := answeredTextChildren(source, count, children); ok {
			return result
		}
	}
	hypertext := C.atspi_accessible_get_hypertext_iface(source)
	if hypertext == nil {
		return nil
	}
	defer C.g_object_unref(C.gpointer(hypertext))
	links := int(C.atspi_hypertext_get_n_links(hypertext, nil))
	if links <= 0 || links != len(children) {
		return nil
	}
	text := C.atspi_accessible_get_text_iface(source)
	if text == nil {
		return nil
	}
	defer C.g_object_unref(C.gpointer(text))
	known := make(map[ObjectID]bool, len(children))
	for _, child := range children {
		known[child] = true
	}
	var result []TextChild
	previous := -1
	for index := 0; index < links; index++ {
		if ctx.Err() != nil {
			return nil
		}
		link := C.atspi_hypertext_get_link(hypertext, C.gint(index), nil)
		if link == nil {
			return nil
		}
		start := int(C.atspi_hyperlink_get_start_index(link, nil))
		end := int(C.atspi_hyperlink_get_end_index(link, nil))
		child := C.atspi_hyperlink_get_object(link, 0, nil)
		var id ObjectID
		if child != nil {
			id = nativeObjectID(child)
			C.g_object_unref(C.gpointer(child))
		}
		C.g_object_unref(C.gpointer(link))
		if start <= previous || end != start+1 || start < 0 || end > count || !known[id] {
			return nil
		}
		value := C.atspi_text_get_text(text, C.gint(start), C.gint(end), nil)
		placeholder := value != nil && C.GoString(value) == "\ufffc"
		if value != nil {
			C.g_free(C.gpointer(value))
		}
		if !placeholder {
			return nil
		}
		delete(known, id)
		result = append(result, TextChild{Offset: start, Child: id})
		previous = start
	}
	return result
}

// answeredTextChildren applies the same checks to links read in a batch. It
// reports false when they are incomplete and have to be read individually.
func answeredTextChildren(source *C.AtspiAccessible, count int, children []ObjectID) ([]TextChild, bool) {
	native := C.cthulhu_answer_contents(source, C.gint(count))
	if native == nil {
		return nil, false
	}
	contents := []rune(C.GoString(native))
	known := make(map[ObjectID]bool, len(children))
	for _, child := range children {
		known[child] = true
	}
	result := make([]TextChild, 0, len(children))
	previous := -1
	for index := range children {
		var start, end C.gint
		var busName, path *C.gchar
		if C.cthulhu_answer_link_at(source, C.gint(index), &start, &end, &busName, &path) == 0 {
			return nil, false
		}
		offset, id := int(start), NewObjectID(C.GoString(busName), C.GoString(path))
		if offset <= previous || int(end) != offset+1 || offset >= len(contents) ||
			contents[offset] != '\ufffc' || !known[id] {
			return nil, true
		}
		delete(known, id)
		result = append(result, TextChild{Offset: offset, Child: id})
		previous = offset
	}
	return result, true
}

// Firefox exposes ordinary paragraphs with a Text interface and no accessible
// name. A bounded digest gives subtree recovery positive content evidence.
// Larger leaves remain eligible for the ordinary neighbor fallback.
func captureUnnamedDocumentText(ctx context.Context, source *C.AtspiAccessible, snapshot *Snapshot) {
	if snapshot.Name != "" || snapshot.Editable || snapshot.CharacterCount <= 0 ||
		snapshot.CharacterCount > maxSnapshotFieldLength || ctx.Err() != nil {
		return
	}
	switch snapshot.Role {
	case "paragraph", "static", "text", "heading":
	default:
		return
	}
	text := C.atspi_accessible_get_text_iface(source)
	if text == nil {
		return
	}
	defer C.g_object_unref(C.gpointer(text))
	var nativeErr *C.GError
	value := C.cthulhu_object_contents(source, text, C.gint(snapshot.CharacterCount), &nativeErr)
	if nativeErr != nil {
		C.g_error_free(nativeErr)
	}
	if value == nil {
		return
	}
	defer C.g_free(C.gpointer(value))
	if nativeErr != nil || ctx.Err() != nil {
		return
	}
	content := C.GoString(value)
	if !utf8.ValidString(content) || utf8.RuneCountInString(content) != snapshot.CharacterCount {
		return
	}
	snapshot.DocumentTextDigest = sha256.Sum256([]byte(content))
	// Gecko headings can expose their complete visible text directly while
	// reporting an empty accessible name and no static children. Retain
	// that bounded label for structural navigation and the heading list.
	if snapshot.Role == "heading" {
		snapshot.Text = sanitizeSnapshotField(content)
	}
}
