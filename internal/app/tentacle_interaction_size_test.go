// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"strings"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

func TestEditorSubmissionFitsInteractiveArgumentLimit(t *testing.T) {
	text := strings.Repeat("line of pasted text\n", 16384/20)
	if !fitsTentacleArguments(tentaclewire.Submission{Activated: "send", Values: map[string]tentaclewire.Value{"prompt": {Text: text}}}) {
		t.Fatal("a full editor of ordinary text must fit")
	}
	escaped := strings.Repeat("<", 16384)
	if fitsTentacleArguments(tentaclewire.Submission{Activated: "send", Values: map[string]tentaclewire.Value{"prompt": {Text: escaped}, "other": {Text: escaped}}}) {
		t.Fatal("oversized submission reported as fitting")
	}
}
