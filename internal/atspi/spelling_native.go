// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

/*
#include "adapter_native.h"
*/
import "C"

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"unsafe"
)

const maxSpellingObjects = 256

// spellingState belongs to the GLib owner. The document is the text a GTK
// dialog is checking, found in the focus history and kept while the dialog is
// open: moving through its controls can push it out of that history.
type spellingState struct {
	window   ObjectID
	document *C.AtspiAccessible
	focus    thunderbirdSpellingFocus
	read     bool // A word or result has been read from this window.
}

func (adapter *Adapter) resetSpelling() {
	adapter.forgetSpellingDocument()
	adapter.spelling = spellingState{}
}

func (adapter *Adapter) forgetSpellingDocument() {
	if adapter.spelling.document != nil {
		C.g_object_unref(C.gpointer(adapter.spelling.document))
		adapter.spelling.document = nil
	}
}

// spellingEvent reads a spelling dialog after an event which can change its
// word. The word is a plain label, so it never has focus. Applications update
// the whole dialog before answering requests, so one read is consistent.
func (adapter *Adapter) spellingEvent(event *C.AtspiEvent, eventType string) *Event {
	focus := eventType == FocusEvent || eventType == FocusedStateEvent
	switch eventType {
	case WindowActivatedEvent, SelectionChangedEvent, AccessibleNameEvent, FocusEvent:
	case FocusedStateEvent:
		if event.detail1 == 0 {
			return nil
		}
	default:
		return nil
	}
	kind := spellingApplication(adapter.applicationProcess(event.source))
	if kind == noSpellingDialog {
		return nil
	}
	window := C.cthulhu_window_ancestor(event.source)
	if window == nil {
		return nil
	}
	defer C.g_object_unref(C.gpointer(window))
	id := nativeObjectID(window)
	known := id == adapter.spelling.window
	if !known && !nativeSpellingWindow(window, kind) {
		return nil
	}
	if !known {
		adapter.resetSpelling()
		adapter.spelling.window = id
	}
	nextWord := focus && kind == thunderbirdSpellingDialog &&
		adapter.spelling.focus.nextWord(eventType, nativeElementID(event.source))
	// Otherwise focus matters only until the dialog has shown its first word.
	if focus && adapter.spelling.read && !nextWord {
		return nil
	}
	result := NewEvent(SpellingErrorEvent, Snapshot{BusName: id.BusName, Path: id.Path,
		ApplicationProcess: adapter.applicationProcess(event.source)})
	result.Window = id
	result.Foreground = adapter.Foreground()
	result.ForegroundMismatch = !adapter.matchForeground(event.source, window, id, nil, false)
	if result.ForegroundMismatch {
		return nil
	}
	spelling := nativeSpellingError(window, kind)
	if spelling == nil {
		return nil
	}
	adapter.spelling.read = true
	switch kind {
	case gtkSpellingDialog:
		if eventType == WindowActivatedEvent {
			adapter.forgetSpellingDocument()
		}
		if offset := adapter.spellingOffset(id, spelling.Word); offset >= 0 {
			spelling.Position = strconv.Itoa(offset)
			spelling.Sentence = nativeSentenceAt(adapter.spelling.document, offset)
		}
	case thunderbirdSpellingDialog:
		spelling.Position = strconv.Itoa(adapter.spelling.focus.words)
	}
	result.Spelling = spelling
	return &result
}

// spellingOffset is where the application stopped in its document, or -1.
func (adapter *Adapter) spellingOffset(dialog ObjectID, word string) int {
	if word == "" {
		return -1
	}
	if adapter.spelling.document != nil {
		return nativeWordOffset(adapter.spelling.document, word)
	}
	for _, item := range slices.Backward(adapter.nativeFocus) {
		if item.id.BusName != dialog.BusName {
			continue
		}
		window := C.cthulhu_window_ancestor(item.source)
		if window == nil {
			continue
		}
		inDialog := nativeObjectID(window) == dialog
		C.g_object_unref(C.gpointer(window))
		if inDialog {
			continue
		}
		if offset := nativeWordOffset(item.source, word); offset >= 0 {
			adapter.spelling.document = (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(item.source)))
			return offset
		}
	}
	return -1
}

// nativeWordOffset finds the word at the selection, or at the caret: Pluma
// selects each word except the first, where it only moves the caret.
func nativeWordOffset(source *C.AtspiAccessible, word string) int {
	text := C.atspi_accessible_get_text_iface(source)
	if text == nil {
		return -1
	}
	defer C.g_object_unref(C.gpointer(text))
	offset := int(C.atspi_text_get_caret_offset(text, nil))
	if ranges := nativeSelectionRanges(source); len(ranges) != 0 {
		offset = ranges[0][0]
	}
	end := offset + utf8.RuneCountInString(word)
	if offset < 0 || end > int(C.atspi_text_get_character_count(text, nil)) {
		return -1
	}
	content := C.atspi_text_get_text(text, C.gint(offset), C.gint(end), nil)
	defer C.g_free(C.gpointer(content))
	if C.GoString(content) != word {
		return -1
	}
	return offset
}

func nativeSentenceAt(source *C.AtspiAccessible, offset int) string {
	text := C.atspi_accessible_get_text_iface(source)
	if text == nil {
		return ""
	}
	defer C.g_object_unref(C.gpointer(text))
	sentence := C.atspi_text_get_string_at_offset(text, C.gint(offset), C.ATSPI_TEXT_GRANULARITY_SENTENCE, nil)
	if sentence == nil {
		return ""
	}
	defer C.g_boxed_free(C.atspi_text_range_get_type(), C.gpointer(sentence))
	return strings.TrimSpace(sanitizeSnapshotField(C.GoString(sentence.content)))
}

func nativeSpellingWindow(window *C.AtspiAccessible, kind spellingDialog) bool {
	role := C.atspi_accessible_get_role(window, nil)
	switch kind {
	case gtkSpellingDialog:
		return (role == C.ATSPI_ROLE_FRAME || role == C.ATSPI_ROLE_DIALOG) && nativeHasState(window, C.ATSPI_STATE_MODAL)
	case libreOfficeSpellingDialog:
		return role == C.ATSPI_ROLE_DIALOG && nativeElementID(window) == "SpellingDialog"
	case thunderbirdSpellingDialog:
		return nativeElementID(window) == "spellCheckDlg"
	}
	return false
}

// spellingWidget holds a reference owned by nativeSpellingWidgets.
type spellingWidget struct {
	source *C.AtspiAccessible
	parent *C.AtspiAccessible
	role   C.AtspiRole
	id     string
}

// nativeSpellingWidgets lists a dialog's objects in order. It does not enter
// lists or tables, which hold every suggestion. The caller releases them.
func nativeSpellingWidgets(window *C.AtspiAccessible, ids bool) []spellingWidget {
	widgets := []spellingWidget{{source: (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(window)))}}
	for index := 0; index < len(widgets) && len(widgets) < maxSpellingObjects; index++ {
		parent := widgets[index]
		switch parent.role {
		case C.ATSPI_ROLE_TABLE, C.ATSPI_ROLE_TREE_TABLE, C.ATSPI_ROLE_LIST, C.ATSPI_ROLE_LIST_BOX, C.ATSPI_ROLE_COMBO_BOX, C.ATSPI_ROLE_MENU:
			continue
		}
		count := min(int(C.atspi_accessible_get_child_count(parent.source, nil)), maxSpellingObjects-len(widgets))
		for position := 0; position < count; position++ {
			child := C.atspi_accessible_get_child_at_index(parent.source, C.gint(position), nil)
			if child == nil {
				continue
			}
			widget := spellingWidget{source: child, parent: parent.source, role: C.atspi_accessible_get_role(child, nil)}
			if ids {
				widget.id = nativeElementID(child)
			}
			widgets = append(widgets, widget)
		}
	}
	return widgets
}

func nativeSpellingError(window *C.AtspiAccessible, kind spellingDialog) *SpellingError {
	widgets := nativeSpellingWidgets(window, kind != gtkSpellingDialog)
	defer func() {
		for _, widget := range widgets {
			C.g_object_unref(C.gpointer(widget.source))
		}
	}()
	byID := func(id string) *C.AtspiAccessible {
		for _, widget := range widgets {
			if widget.id == id {
				return widget.source
			}
		}
		return nil
	}
	switch kind {
	case gtkSpellingDialog:
		return gtkSpellingError(widgets)
	case libreOfficeSpellingDialog:
		return libreOfficeSpellingError(byID("errorsentence"), byID("suggestionslb"))
	case thunderbirdSpellingDialog:
		return thunderbirdSpellingError(byID("MisspelledWord"), byID("ReplaceWordInput"), byID("Ignore"))
	}
	return nil
}

// gtkSpellingError reads the dialog shared by Pluma and gedit. The word is the
// label beside the replacement entry which is not a caption.
func gtkSpellingError(widgets []spellingWidget) *SpellingError {
	entry, suggestions := -1, false
	for index, widget := range widgets {
		switch widget.role {
		case C.ATSPI_ROLE_TEXT, C.ATSPI_ROLE_ENTRY:
			if entry < 0 && nativeHasState(widget.source, C.ATSPI_STATE_SINGLE_LINE) {
				entry = index
			}
		case C.ATSPI_ROLE_TABLE, C.ATSPI_ROLE_TREE_TABLE:
			suggestions = true
		}
	}
	if entry < 0 || !suggestions {
		return nil
	}
	// The entry's row and the word share a panel; look outward from the entry.
	word := ""
	container := widgets[entry].parent
	for depth := 0; container != nil && word == "" && depth < 3; depth++ {
		for _, widget := range widgets {
			if widget.parent != container || widget.role != C.ATSPI_ROLE_LABEL || nativeHasRelation(widget.source) {
				continue
			}
			if text := nativeObjectText(widget.source); text != "" && !isCaption(text) {
				word = text
				break
			}
		}
		next := (*C.AtspiAccessible)(nil)
		for _, widget := range widgets {
			if widget.source == container {
				next = widget.parent
			}
		}
		container = next
	}
	if word == "" {
		return nil
	}
	if !nativeHasState(widgets[entry].source, C.ATSPI_STATE_SENSITIVE) {
		return &SpellingError{Message: word}
	}
	return &SpellingError{Word: word, Suggestion: nativeObjectText(widgets[entry].source), SuggestionLabel: nativeLabelText(widgets[entry].source)}
}

// libreOfficeSpellingError finds the word in the sentence shown for editing:
// only the word being checked is red.
func libreOfficeSpellingError(sentence, suggestions *C.AtspiAccessible) *SpellingError {
	if sentence == nil || suggestions == nil {
		return nil
	}
	paragraphs := min(int(C.atspi_accessible_get_child_count(sentence, nil)), 8)
	for index := 0; index < paragraphs; index++ {
		paragraph := C.atspi_accessible_get_child_at_index(sentence, C.gint(index), nil)
		if paragraph == nil {
			continue
		}
		word, start := nativeRedText(paragraph)
		content := nativeObjectText(paragraph)
		position := strconv.Itoa(index) + "/" + strconv.Itoa(start) + "/" + content
		C.g_object_unref(C.gpointer(paragraph))
		if word == "" {
			continue
		}
		result := &SpellingError{Word: word, SuggestionLabel: nativeLabelText(suggestions), Sentence: content, Position: position}
		if child := C.cthulhu_table_selected_child(suggestions); child != nil {
			if nativeHasState(suggestions, C.ATSPI_STATE_SENSITIVE) {
				result.Suggestion = nativeObjectText(child)
			}
			C.g_object_unref(C.gpointer(child))
		}
		return result
	}
	return nil
}

func thunderbirdSpellingError(word, entry, ignore *C.AtspiAccessible) *SpellingError {
	if word == nil || entry == nil || ignore == nil {
		return nil
	}
	text := nativeObjectText(word)
	if text == "" {
		return nil // The dialog opens before its first word arrives.
	}
	if !nativeHasState(ignore, C.ATSPI_STATE_SENSITIVE) {
		// With nothing left to ignore, the word's place holds the result.
		return &SpellingError{Message: text}
	}
	return &SpellingError{Word: text, Suggestion: nativeObjectText(entry), SuggestionLabel: nativeLabelText(entry)}
}

func nativeHasState(source *C.AtspiAccessible, state C.AtspiStateType) bool {
	// State events can still be queued behind the one being handled.
	C.atspi_accessible_clear_cache_single(source)
	states := C.atspi_accessible_get_state_set(source)
	if states == nil {
		return false
	}
	defer C.g_object_unref(C.gpointer(states))
	return C.atspi_state_set_contains(states, state) != 0
}

func nativeHasRelation(source *C.AtspiAccessible) bool {
	relations := C.atspi_accessible_get_relation_set(source, nil)
	if relations == nil {
		return false
	}
	defer C.g_array_unref(relations)
	for index := range int(relations.len) {
		C.g_object_unref(C.gpointer(nativeRelationAt(relations, index)))
	}
	return relations.len != 0
}

func nativeRelationAt(relations *C.GArray, index int) *C.AtspiRelation {
	return unsafe.Slice((**C.AtspiRelation)(unsafe.Pointer(relations.data)), int(relations.len))[index]
}

// nativeLabelText is the text of an object's label, without its colon.
func nativeLabelText(source *C.AtspiAccessible) string {
	label := ""
	if relations := C.atspi_accessible_get_relation_set(source, nil); relations != nil {
		for index := range int(relations.len) {
			relation := nativeRelationAt(relations, index)
			if label == "" && C.atspi_relation_get_relation_type(relation) == C.ATSPI_RELATION_LABELLED_BY && C.atspi_relation_get_n_targets(relation) > 0 {
				if target := C.atspi_relation_get_target(relation, 0); target != nil {
					label = nativeObjectText(target)
					C.g_object_unref(C.gpointer(target))
				}
			}
			C.g_object_unref(C.gpointer(relation))
		}
		C.g_array_unref(relations)
	}
	return strings.TrimRight(label, ":： ")
}

// nativeObjectText prefers live text over the name, which can be cached.
func nativeObjectText(source *C.AtspiAccessible) string {
	if text := C.atspi_accessible_get_text_iface(source); text != nil {
		defer C.g_object_unref(C.gpointer(text))
		content := C.atspi_text_get_text(text, 0, C.gint(min(int(C.atspi_text_get_character_count(text, nil)), maxSnapshotFieldLength)), nil)
		defer C.g_free(C.gpointer(content))
		return strings.TrimSpace(sanitizeSnapshotField(C.GoString(content)))
	}
	name := C.atspi_accessible_get_name(source, nil)
	defer C.g_free(C.gpointer(name))
	return strings.TrimSpace(sanitizeSnapshotField(C.GoString(name)))
}

// nativeElementID is the toolkit's own identifier, which is never translated.
func nativeElementID(source *C.AtspiAccessible) string {
	id := C.atspi_accessible_get_accessible_id(source, nil)
	result := C.GoString(id)
	C.g_free(C.gpointer(id))
	if result != "" {
		return result
	}
	attributes := C.atspi_accessible_get_attributes(source, nil)
	if attributes == nil {
		return ""
	}
	defer C.g_hash_table_unref(attributes)
	return nativeAttribute(attributes, "id")
}

func nativeAttribute(attributes *C.GHashTable, name string) string {
	key := C.CString(name)
	defer C.free(unsafe.Pointer(key))
	return C.GoString((*C.char)(C.g_hash_table_lookup(attributes, C.gconstpointer(unsafe.Pointer(key)))))
}

func nativeRedText(source *C.AtspiAccessible) (string, int) {
	text := C.atspi_accessible_get_text_iface(source)
	if text == nil {
		return "", 0
	}
	defer C.g_object_unref(C.gpointer(text))
	count := min(int(C.atspi_text_get_character_count(text, nil)), maxSelectedCharacters)
	for offset, runs := 0, 0; offset < count && runs < maxSpellingObjects; runs++ {
		var start, end C.gint
		attributes := C.atspi_text_get_attribute_run(text, C.gint(offset), 0, &start, &end, nil)
		if attributes == nil {
			return "", 0
		}
		color := strings.ReplaceAll(nativeAttribute(attributes, "fg-color"), " ", "")
		C.g_hash_table_unref(attributes)
		if color == "255,0,0" && end > start {
			content := C.atspi_text_get_text(text, start, end, nil)
			word := strings.Trim(sanitizeSnapshotField(C.GoString(content)), " .,;:!?")
			C.g_free(C.gpointer(content))
			return word, int(start)
		}
		offset = max(int(end), offset+1)
	}
	return "", 0
}
