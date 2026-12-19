// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

/*
#include "adapter_native.h"
*/
import "C"

import (
	"strings"
	"time"
	"unsafe"
)

func nativeMnemonic(source *C.AtspiAccessible) string {
	action := C.atspi_accessible_get_action_iface(source)
	if action == nil {
		return ""
	}
	defer C.g_object_unref(C.gpointer(action))
	if C.atspi_action_get_n_actions(action, nil) <= 0 {
		return ""
	}
	binding := C.atspi_action_get_key_binding(action, 0, nil)
	defer C.g_free(C.gpointer(binding))
	parts := strings.Split(C.GoString(binding), ";")
	if len(parts) == 0 {
		return ""
	}
	// AT-SPI's first field is the mnemonic. Empty mnemonic fields must not
	// turn an unrelated accelerator into a fabricated mnemonic.
	return sanitizeSnapshotField(parts[0])
}

func nativeTextErrors(text *C.AtspiText, start, end int) (bool, bool) {
	return TextErrorsInRange(nativeTextAttributeRuns(text, start, end, TextAttributeRun{}), start, end)
}

func nativeTextAttributeRun(text *C.AtspiText, offset int) TextAttributeRun {
	if offset < 0 {
		return TextAttributeRun{}
	}
	var start, end C.gint
	attributes := C.atspi_text_get_attribute_run(text, C.gint(offset), 0, &start, &end, nil)
	if attributes == nil {
		return TextAttributeRun{}
	}
	defer C.g_hash_table_unref(attributes)
	run := TextAttributeRun{Start: int(start), End: int(end), Values: make(map[string]string)}
	for _, key := range spokenCharacterAttributeKeys {
		name := C.CString(key)
		value := C.g_hash_table_lookup(attributes, C.gconstpointer(unsafe.Pointer(name)))
		C.free(unsafe.Pointer(name))
		if value != nil {
			run.Values[key] = sanitizeSnapshotField(C.GoString((*C.char)(value)))
		}
	}
	return run
}

// Each provider request can block. Stop after a bounded number of runs and a
// short deadline; the caret run is still available if a provider is slow.
func nativeTextAttributeRuns(text *C.AtspiText, start, end int, caret TextAttributeRun) []TextAttributeRun {
	if start < 0 || end <= start {
		return nil
	}
	deadline := time.Now().Add(60 * time.Millisecond)
	var runs []TextAttributeRun
	for offset := start; offset < end && len(runs) < 32 && time.Now().Before(deadline); {
		run := caret
		if offset < run.Start || offset >= run.End {
			run = nativeTextAttributeRun(text, offset)
		}
		if run.End <= offset {
			break
		}
		runs = append(runs, run)
		offset = run.End
	}
	if caret.End > caret.Start && caret.End > start && caret.Start < end {
		covered := false
		for _, run := range runs {
			covered = covered || run.Start == caret.Start && run.End == caret.End
		}
		if !covered {
			runs = append(runs, caret)
		}
	}
	return runs
}

// Queries stay on the GLib owner. This copies only container metadata, bounded
// by depth and time, and never scans children or retains native references.
func nativeSpeechContext(source *C.AtspiAccessible) ([]Snapshot, []Snapshot) {
	result := make([]Snapshot, 0)
	brailleContext := make([]Snapshot, 0)
	speechOpen := true
	current := C.atspi_accessible_get_parent(source, nil)
	deadline := time.Now().Add(100 * time.Millisecond)
	for depth := 0; current != nil && depth < 16 && time.Now().Before(deadline); depth++ {
		roleName := C.atspi_accessible_get_role_name(current, nil)
		role := C.GoString(roleName)
		C.g_free(C.gpointer(roleName))
		if role == "application" || role == "frame" || role == "window" || role == "dialog" {
			speechOpen = false
		}
		id := nativeObjectID(current)
		item := Snapshot{BusName: id.BusName, Path: id.Path, Role: role}
		name := C.atspi_accessible_get_name(current, nil)
		item.Name = sanitizeSnapshotField(C.GoString(name))
		C.g_free(C.gpointer(name))
		if role == "application" {
			brailleContext = append(brailleContext, item)
			break
		}
		if speechOpen {
			switch role {
			case "article", "block quote", "blockquote", "list", "list box", "table", "tree table", "panel", "grouping", "landmark", "form", "section", "document spreadsheet", "link":
				if (role == "list" || role == "list box") && time.Now().Before(deadline) {
					var childError *C.GError
					count := C.atspi_accessible_get_child_count(current, &childError)
					item.ChildCount, item.ChildCountKnown = int(count), childError == nil && count >= 0
					if childError != nil {
						C.g_error_free(childError)
					}
				}
				if role == "section" || role == "form" || role == "landmark" || role == "table" {
					attributes := C.atspi_accessible_get_attributes(current, nil)
					if attributes != nil {
						for _, field := range []struct {
							key    string
							target *string
						}{{"xml-roles", &item.XMLRoles}, {"tag", &item.HTMLTag}} {
							key := C.CString(field.key)
							*field.target = sanitizeSnapshotField(C.GoString((*C.char)(C.g_hash_table_lookup(attributes, C.gconstpointer(unsafe.Pointer(key))))))
							C.free(unsafe.Pointer(key))
						}
						key := C.CString("layout-guess")
						item.LayoutTable = C.GoString((*C.char)(C.g_hash_table_lookup(attributes, C.gconstpointer(unsafe.Pointer(key))))) == "true"
						C.free(unsafe.Pointer(key))
						C.g_hash_table_unref(attributes)
					}
				}
				result = append(result, item)
			}
		}
		brailleContext = append(brailleContext, item)
		parent := C.atspi_accessible_get_parent(current, nil)
		C.g_object_unref(C.gpointer(current))
		current = parent
	}
	if current != nil {
		C.g_object_unref(C.gpointer(current))
	}
	return result, brailleContext
}

// Spell checkers often publish their result after a delimiter was typed. Like
// Orca, inspect the preceding word when the caret's word is empty/whitespace.
// This runs only on the GLib owner and retains no native references.
func captureNativeProofingWord(source *C.AtspiAccessible, snapshot *Snapshot) {
	snapshot.Misspelled, snapshot.GrammarError = false, false
	if snapshot.Role == "password text" || !snapshot.Editable || snapshot.ReadOnly || !snapshot.TextCaretKnown {
		return
	}
	text := C.atspi_accessible_get_text_iface(source)
	if text == nil {
		return
	}
	defer C.g_object_unref(C.gpointer(text))
	offset := snapshot.BrailleCaret
	for attempt := 0; attempt < 2 && offset >= 0; attempt++ {
		var nativeErr *C.GError
		word := C.cthulhu_text_get_string_at_offset(text, C.gint(offset), C.ATSPI_TEXT_GRANULARITY_WORD, &nativeErr)
		if nativeErr != nil {
			C.g_error_free(nativeErr)
			if word != nil {
				C.g_boxed_free(C.atspi_text_range_get_type(), C.gpointer(word))
			}
			return
		}
		if word == nil {
			return
		}
		value, start, end := C.GoString(word.content), int(word.start_offset), int(word.end_offset)
		C.g_boxed_free(C.atspi_text_range_get_type(), C.gpointer(word))
		if strings.TrimSpace(value) == "" || end <= start {
			if start >= 0 && start <= offset {
				offset = start - 1
			} else {
				offset--
			}
			continue
		}
		snapshot.CaretWord, snapshot.CaretWordStart, snapshot.CaretWordEnd = sanitizeSnapshotField(value), start, end
		spelling, grammar := nativeTextErrors(text, start, end)
		embeddedSpelling, embeddedGrammar := TextErrorsInRange(snapshot.TextAttributeRuns, start, end)
		spelling, grammar = spelling || embeddedSpelling, grammar || embeddedGrammar
		snapshot.Misspelled, snapshot.GrammarError = spelling, grammar
		return
	}
}

// An editable browser line can contain embedded objects whose proofing runs
// live on the child Text interface. Map just their error metadata to the native
// placeholder offset. Text, caret offsets and Braille mappings stay unchanged.
// The expansion budget bounds traversal and excludes password children.
func nativeEmbeddedProofingRuns(source *C.AtspiAccessible, content string, start int) []TextAttributeRun {
	if start < 0 || !strings.ContainsRune(content, '\ufffc') {
		return nil
	}
	budget := embeddedTextBudget{nodes: 32, characters: maxSnapshotFieldLength,
		deadline: time.Now().Add(60 * time.Millisecond), captureErrors: true}
	var runs []TextAttributeRun
	for index, char := range []rune(content) {
		if char != '\ufffc' {
			continue
		}
		if budget.nodes <= 0 || time.Now().After(budget.deadline) {
			break
		}
		budget.nodes--
		budget.misspelled, budget.grammarError = false, false
		_ = expandNativeEmbeddedChild(source, start+index, 1, &budget)
		invalid := ""
		if budget.misspelled {
			invalid = "spelling"
		}
		if budget.grammarError {
			if invalid != "" {
				invalid += ","
			}
			invalid += "grammar"
		}
		if invalid != "" {
			runs = append(runs, TextAttributeRun{Start: start + index, End: start + index + 1, Values: map[string]string{"invalid": invalid}})
		}
	}
	return runs
}
