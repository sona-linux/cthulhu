// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import "strings"

// TextAttributesMisspelled recognizes Gecko, Chromium, LibreOffice and native
// toolkit markers. Chromium can put both errors in a comma-separated value.
func TextAttributesMisspelled(values map[string]string) bool {
	if invalidTextAttributeContains(values["invalid"], "spelling") {
		return true
	}
	for _, key := range []string{"invalid-spelling", "text-spelling", "spelling"} {
		switch values[key] {
		case "spelling", "true", "misspelled":
			return true
		}
	}
	// A grammar-only invalid run may also have a generic error underline.
	if TextAttributesGrammarError(values) {
		return false
	}
	return values["underline"] == "error" || values["underline"] == "spelling"
}

func TextAttributesGrammarError(values map[string]string) bool {
	return invalidTextAttributeContains(values["invalid"], "grammar") || values["underline"] == "grammar"
}

func invalidTextAttributeContains(value, marker string) bool {
	for _, token := range strings.Split(value, ",") {
		if strings.TrimSpace(token) == marker {
			return true
		}
	}
	return false
}

// TextErrorsInRange ignores adjacent runs, empty ranges and malformed runs.
// All offsets are native Unicode character offsets, never UTF-8 byte indices.
func TextErrorsInRange(runs []TextAttributeRun, start, end int) (misspelled, grammarError bool) {
	if start < 0 || end <= start {
		return false, false
	}
	for _, run := range runs {
		if run.Start >= run.End || run.End <= start || run.Start >= end {
			continue
		}
		misspelled = misspelled || TextAttributesMisspelled(run.Values)
		grammarError = grammarError || TextAttributesGrammarError(run.Values)
	}
	return
}
