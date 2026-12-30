// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// wholeLines drops the unfinished line at the end of a batch of text. A
// batch without a line break ends after its last space, if it has one.
func wholeLines(text string) string {
	if index := strings.LastIndexByte(text, '\n'); index >= 0 {
		return text[:index+1]
	}
	if index := strings.LastIndexFunc(text, unicode.IsSpace); index >= 0 {
		_, size := utf8.DecodeRuneInString(text[index:])
		return text[:index+size]
	}
	return text
}
