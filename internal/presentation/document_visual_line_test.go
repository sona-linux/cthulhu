// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package presentation

import (
	"git.stormux.org/storm/cthulhu/internal/atspi"
	"testing"
)

func TestVisualLineSpeechRetainsInlineLinkRoles(t *testing.T) {
	plain := atspi.Snapshot{BusName: ":1.20", Path: "/plain", Role: "static"}
	link := atspi.Snapshot{BusName: ":1.20", Path: "/link", Role: "link", Visited: true}
	other := atspi.Snapshot{BusName: ":1.20", Path: "/other", Role: "link"}
	line := atspi.DocumentLine{
		Contents: []atspi.DocumentContent{
			{Snapshot: plain, Text: "Before "},
			{Snapshot: plain, Text: "split"}, {Snapshot: plain, Text: " link", RawText: " link"},
			{Snapshot: other, Text: "Next", Separator: " "},
			{Snapshot: plain, Text: " after"}, {Snapshot: plain, Text: "."},
		},
		SourceContexts: [][]atspi.Snapshot{{plain}, {plain, link}, {plain, link}, {other}, {plain}, {plain}},
	}
	spoken := DocumentVisualLineForSpeech(line)
	if got := DocumentLineText(spoken); got != "Before, split link, visited link, Next, link, after." {
		t.Fatalf("speech = %q", got)
	}
	if len(line.Contents) != 6 || line.Contents[1].Snapshot.Role != "static" {
		t.Fatal("speech conversion changed routing sources")
	}
	if len(spoken.SourceContexts) != 6 {
		t.Fatal("lost privacy sources")
	}
}
