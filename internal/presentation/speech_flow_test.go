// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package presentation

import (
	"reflect"
	"strings"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
)

func TestSpeechFlowControlOrderAndPausesAreIndependent(t *testing.T) {
	for _, before := range []bool{false, true} {
		for _, pauses := range []bool{false, true} {
			reading := config.DefaultSettings().Reading
			reading.SpeakRoleBeforeContent, reading.EnablePauseBreaks = before, pauses
			reading.EnablePositionSpeaking = true
			options := DefaultOptions()
			options.Reading = &reading
			for _, test := range []struct {
				snapshot atspi.Snapshot
				parts    []string
			}{
				{atspi.Snapshot{Name: "Home", Role: "link", Visited: true}, []string{"Home", "visited link"}},
				{atspi.Snapshot{Name: "Save, draft.", Role: "button", Description: "Save document"}, []string{"Save, draft.", "button", "Save document"}},
				{atspi.Snapshot{Name: "Updates", Role: "check box", Checked: true}, []string{"Updates", "check box", "checked"}},
				{atspi.Snapshot{Name: "Documents", Role: "list item", Selected: true, HasPopup: true, Description: "Shared files", PositionInSet: 2, SetSize: 5}, []string{"Documents", "list item", "selected", "Shared files", "2 of 5", "has popup"}},
				{atspi.Snapshot{Name: "Overview", Role: "heading", HeadingLevel: 2}, []string{"Overview", "heading level 2"}},
			} {
				want := append([]string(nil), test.parts...)
				if before {
					want[0], want[1] = want[1], want[0]
				}
				separator := " "
				var chunks []string
				if pauses {
					separator, chunks = ", ", want
				}
				got := FocusSpeechWithOptions(test.snapshot, options)
				if got.Text != strings.Join(want, separator) || !reflect.DeepEqual(got.Chunks, chunks) {
					t.Fatalf("before=%v pauses=%v: %+v, want %q / %q", before, pauses, got, want, chunks)
				}
				reading.OnlySpeakDisplayedText = true
				if got := FocusTextWithOptions(test.snapshot, options); got != test.snapshot.Name {
					t.Fatalf("displayed-only speech = %q", got)
				}
				reading.OnlySpeakDisplayedText = false
			}
		}
	}
}

func TestSpeechFlowNavigationLinksAndRepeatedFragments(t *testing.T) {
	reading := config.DefaultSettings().Reading
	reading.SpeakRoleBeforeContent, reading.EnablePauseBreaks = true, false
	options := DefaultOptions()
	options.Reading = &reading
	var line atspi.DocumentLine
	for _, name := range []string{"Home", "Packages", "Forums", "Wiki", "GitLab", "Security", "AUR", "Download"} {
		line.Contents = append(line.Contents, atspi.DocumentContent{Text: name,
			Snapshot: atspi.Snapshot{BusName: ":1.42", Path: "/" + name, Role: "link"}})
	}
	got := DocumentLineSpeechWithOptions(line, options)
	if got.Text != "link Home link Packages link Forums link Wiki link GitLab link Security link AUR link Download" || len(got.Chunks) != 0 {
		t.Fatalf("navigation speech = %+v", got)
	}
	// Multiple ranges of one accessible must not repeat its role.
	line.Contents = append(line.Contents[:1], atspi.DocumentContent{Text: "page.", Snapshot: line.Contents[0].Snapshot})
	if got := DocumentLineTextWithOptions(line, options); got != "link Home page." {
		t.Fatalf("fragmented link = %q", got)
	}
	reading.OnlySpeakDisplayedText = true
	if got := DocumentLineTextWithOptions(line, options); got != "Home page." {
		t.Fatalf("displayed-only link = %q", got)
	}
}

func TestSpeechFlowVisualHeadingAndInlineLink(t *testing.T) {
	plain := atspi.Snapshot{BusName: ":1.42", Path: "/plain", Role: "static"}
	heading := atspi.Snapshot{BusName: ":1.42", Path: "/heading", Role: "heading", HeadingLevel: 2}
	link := atspi.Snapshot{BusName: ":1.42", Path: "/link", Role: "link", Visited: true}
	line := atspi.DocumentLine{
		Contents:       []atspi.DocumentContent{{Snapshot: plain, Text: "Read"}, {Snapshot: plain, Text: "more."}},
		SourceContexts: [][]atspi.Snapshot{{plain, heading}, {plain, link, heading}},
	}
	reading := config.DefaultSettings().Reading
	reading.SpeakRoleBeforeContent, reading.EnablePauseBreaks = true, false
	options := DefaultOptions()
	options.Reading = &reading
	spoken := DocumentVisualLineForSpeechWithOptions(line, options)
	if got := DocumentLineTextWithOptions(spoken, options); got != "heading level 2 Read visited link more." {
		t.Fatalf("visual line = %q", got)
	}
	if len(line.Contents) != 2 || !reflect.DeepEqual(spoken.SourceContexts, line.SourceContexts) {
		t.Fatal("speech changed source offsets or privacy metadata")
	}
}
