// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"log/slog"
	"strings"
	"unicode"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/presentation"
	"git.stormux.org/storm/cthulhu/internal/review"
)

func presentReadAllResult(logger *slog.Logger, speech speechEnqueuer, result review.Result, options presentation.Options) {
	if result.ReadAllContext == nil || result.ReadAllContext.Err() != nil {
		return
	}
	text := ""
	origin := speechOriginUnknown
	var parts []readAllPart
	// A batch carries no more once it fails. Only a failure before anything
	// was read is reported; later, the reading simply ends at the last line.
	more := result.ReadAllMore
	if result.Err != nil {
		logger.Warn("read all failed", "error", result.Err, "continued", result.ReadAllContinued, "lines", len(result.ReadAllLines))
	}
	if result.Err != nil && !result.ReadAllContinued && len(result.ReadAllLines) == 0 {
		text = "Could not read from current location."
	} else {
		origin = speechOriginLocal
		// Keep semantic roles audible in continuous reading, without firing all
		// the page's sound cues before the speech has reached those objects.
		options.TextErrorSoundsOnly = true
		// Python reads each cell once in Say All rather than expanding every
		// cell into the same complete row.
		reading := config.DefaultSettings().Reading
		if options.Reading != nil {
			reading = *options.Reading
		}
		reading.ReadFullRowInDocumentTable, reading.ReadFullRowInSpreadSheet = false, false
		options.Reading = &reading
		options.ReadFullRowInGUITable = false
		for index, line := range result.ReadAllLines {
			if len(line.Contents) > 1 && len(line.SourceContexts) == len(line.Contents) {
				line = presentation.DocumentVisualLineForSpeechWithOptions(line, options)
			}
			if spoken := presentation.DocumentLineSpeechWithOptions(line, options); spoken.Text != "" {
				// One request owns the original observation ticket. Conservatively
				// keep the entire reading private if any spoken line is sensitive
				// or lacks source metadata, including sentence-mode continuations.
				if source := documentLineSpeechOrigin(line); source != speechOriginLocal {
					origin = source
				}
				var began func()
				if result.ReadAllProgress != nil {
					began = func() { result.ReadAllProgress(index) }
				}
				if more != nil {
					// Speech reaching this batch asks for the next one.
					progress, next := began, more
					began = func() {
						if progress != nil {
							progress()
						}
						next()
					}
					more = nil
				}
				values := spoken.Chunks
				if len(values) == 0 {
					values = []string{spoken.Text}
				}
				var chunks []readAllPart
				for _, value := range values {
					chunks = append(chunks, readAllLineParts(value, began, options.SayAllStyle)...)
					began = nil
				}
				// Queue only the proofing cue, at this line's last speech part,
				// rather than playing sounds for unread lines up front.
				cues := presentation.DocumentLineSoundCues(line, options)
				if len(cues) != 0 {
					last := &chunks[len(chunks)-1]
					last.Sound = cues
					last.FallbackText = last.Text
					if options.RoleSoundPresentation == "sound_only" {
						marker := atspi.Snapshot{Misspelled: true}
						fallback := options
						fallback.RoleSoundPresentation = "sound_and_speech"
						last.FallbackText = presentation.SpeechWithOptions(append([]string{last.Text}, presentation.TextErrorIndicators(marker, fallback)...), fallback).Text
					}
				}
				chunks[0].Line = documentSpeechLine(line)
				for index := range chunks {
					chunks[index].VoiceType = documentLineVoice(line)
				}
				chunks[0].Context = line.Context
				parts = append(parts, chunks...)
			}
		}
	}
	if text != "" || len(parts) != 0 {
		speech.Enqueue(speechRequest{origin: origin, Text: text, ReadAll: parts, Role: "system", Cause: "read-all", context: result.ReadAllContext})
	}
	if more != nil {
		// Nothing in this batch was spoken, so no speech will ask for more.
		more()
	}
}

// Keep each source line's first callback attached to its first spoken chunk.
// The review worker tracks line positions, so sentence mode splits within a
// line and never merges lines whose separate progress updates drive the caret.
func readAllLineParts(text string, began func(), style string) []readAllPart {
	if style != "sentence" {
		return []readAllPart{{Text: text, Began: began}}
	}
	runes := []rune(text)
	var parts []readAllPart
	start := 0
	for index, value := range runes {
		if value != '.' && value != '!' && value != '?' {
			continue
		}
		if index+1 < len(runes) && !unicode.IsSpace(runes[index+1]) {
			continue
		}
		chunk := strings.TrimSpace(string(runes[start : index+1]))
		if chunk != "" {
			parts = append(parts, readAllPart{Text: chunk, Began: began})
			began = nil
		}
		start = index + 1
	}
	if tail := strings.TrimSpace(string(runes[start:])); tail != "" {
		parts = append(parts, readAllPart{Text: tail, Began: began})
	}
	return parts
}
