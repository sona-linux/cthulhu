// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package presentation

import (
	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"reflect"
	"strings"
	"testing"
)

func TestTextErrorPresentationModes(t *testing.T) {
	for _, mode := range []string{"speech_only", "sound_only", "sound_and_speech"} {
		for _, available := range []bool{true, false} {
			t.Run(mode+"/"+map[bool]string{true: "available", false: "missing"}[available], func(t *testing.T) {
				options := DefaultOptions()
				options.EnableSound, options.PlaySoundForState = true, true
				options.RoleSoundPresentation = mode
				options.SoundCueAvailable = func(string) bool { return available }
				snapshot := atspi.Snapshot{Path: "/text", Role: "text", Text: "Example", Misspelled: true, GrammarError: true}
				wantSpelling := mode != "sound_only" || !available
				line := atspi.DocumentLine{Contents: []atspi.DocumentContent{{Snapshot: snapshot, Text: snapshot.Text}}}
				for _, text := range []string{FocusTextWithOptions(snapshot, options), DocumentLineTextWithOptions(line, options)} {
					if strings.Contains(text, "misspelled") != wantSpelling || !strings.Contains(text, "grammar error") {
						t.Fatalf("speech = %q", text)
					}
				}
				wantCues := []string(nil)
				if mode != "speech_only" && available {
					wantCues = []string{"misspelled"}
				}
				if got := cueNames(DocumentLineSoundCues(line, options)); !reflect.DeepEqual(got, wantCues) {
					t.Fatalf("cues = %v, want %v", got, wantCues)
				}
				reading := config.DefaultSettings().Reading
				options.Reading = &reading
				for _, disabled := range []string{"indicator", "displayed", "password"} {
					reading.SpeakMisspelledIndicator, reading.OnlySpeakDisplayedText = disabled != "indicator", disabled == "displayed"
					snapshot.Role = "text"
					if disabled == "password" {
						snapshot.Role = "password text"
					}
					if got := TextErrorIndicators(snapshot, options); len(got) != 0 {
						t.Fatalf("%s indicators: %v", disabled, got)
					}
					if got := TextErrorSoundCues(snapshot, options); len(got) != 0 {
						t.Fatalf("%s cues: %v", disabled, got)
					}
				}
			})
		}
	}
}
