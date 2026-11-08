// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"regexp"
	"strings"
)

var mumbleTimestamp = regexp.MustCompile(`^\[\d{2}:\d{2}:\d{2}\]\s*`)

// Match legacy Mumble's inserted-message cleanup. Qt can insert the timestamp
// separately, and uses paragraph separators and noncharacters in its log.
func mumbleMessageText(text string) string {
	text = strings.Map(func(character rune) rune {
		if character >= '\ufdd0' && character <= '\ufdef' {
			return -1
		}
		return character
	}, text)
	text = strings.Join(strings.Fields(text), " ")
	return mumbleTimestamp.ReplaceAllString(text, "")
}
