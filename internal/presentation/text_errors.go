// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package presentation

import (
	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/sound"
)

// The existing indicator preference controls provider spelling and grammar
// annotations, matching Orca. A grammar error never borrows the spelling sound.
func textErrorIndicatorsEnabled(snapshot atspi.Snapshot, options Options) bool {
	reading := readingOptions(options)
	return reading.SpeakMisspelledIndicator && !reading.OnlySpeakDisplayedText && snapshot.Role != "password text" && !snapshot.Defunct
}

func TextErrorIndicators(snapshot atspi.Snapshot, options Options) []string {
	if !textErrorIndicatorsEnabled(snapshot, options) {
		return nil
	}
	var parts []string
	if snapshot.Misspelled {
		if _, replaced := misspelledSoundCue(snapshot, options); !replaced || options.RoleSoundPresentation != "sound_only" {
			parts = append(parts, i18n.T("misspelled"))
		}
	}
	if snapshot.GrammarError {
		parts = append(parts, i18n.T("grammar error"))
	}
	return parts
}

func TextErrorSoundCues(snapshot atspi.Snapshot, options Options) []sound.Cue {
	if cue, ok := misspelledSoundCue(snapshot, options); ok {
		return []sound.Cue{cue}
	}
	return nil
}

func misspelledSoundCue(snapshot atspi.Snapshot, options Options) (sound.Cue, bool) {
	if !textErrorIndicatorsEnabled(snapshot, options) || !snapshot.Misspelled || !options.EnableSound ||
		!options.PlaySoundForState || options.RoleSoundPresentation == "speech_only" || !cueAvailable(options, "misspelled") {
		return sound.Cue{}, false
	}
	return sound.Cue{Name: "misspelled", Pan: objectSoundPan(snapshot, options)}, true
}
