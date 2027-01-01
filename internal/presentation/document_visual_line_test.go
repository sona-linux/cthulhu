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

func TestVisualLineSpeechRetainsPopupItems(t *testing.T) {
	plain := atspi.Snapshot{BusName: ":1.20", Path: "/plain", Role: "static"}
	item := atspi.Snapshot{BusName: ":1.20", Path: "/item", Role: "list item", HasPopup: true, Selected: true}
	entry := atspi.Snapshot{BusName: ":1.20", Path: "/entry", Role: "entry", HasPopup: true}
	line := atspi.DocumentLine{Contents: []atspi.DocumentContent{
		{Snapshot: entry, Text: "Search"}, {Snapshot: plain, Text: " results", RawText: " results"},
		{Snapshot: item, Text: "Shared", Separator: " "}, {Snapshot: item, Text: "files", Separator: " "},
		{Snapshot: plain, Text: "end", Separator: " "},
	}}
	options := DefaultOptions()
	if got := DocumentLineTextWithOptions(DocumentVisualLineForSpeechWithOptions(line, options), options); got != "Search results, Shared files, selected, has popup, end" {
		t.Errorf("verbose visual line = %q", got)
	}
	options.SpeechVerbosityLevel = 0
	if got := DocumentLineTextWithOptions(DocumentVisualLineForSpeechWithOptions(line, options), options); got != "Search results, Shared files, selected, end" {
		t.Errorf("brief visual line = %q", got)
	}
}

func TestVisualLineSpeechKeepsImageRoles(t *testing.T) {
	words := atspi.Snapshot{BusName: ":1.999", Path: "/words", Role: "static"}
	image := atspi.Snapshot{BusName: ":1.999", Path: "/image", Role: "image", Name: "Deprecated"}
	more := atspi.Snapshot{BusName: ":1.999", Path: "/more", Role: "static"}
	line := DocumentVisualLineForSpeech(atspi.DocumentLine{Contents: []atspi.DocumentContent{
		{Snapshot: words, RawText: "frame"}, {Snapshot: image, RawText: "Deprecated", Separator: " "}, {Snapshot: more, RawText: "since 2014", Separator: " "},
	}})
	if got, want := DocumentLineSpeechWithOptions(line, DefaultOptions()).Text, "frame, Deprecated, image, since 2014"; got != want {
		t.Fatalf("speech %q, want %q", got, want)
	}
}
