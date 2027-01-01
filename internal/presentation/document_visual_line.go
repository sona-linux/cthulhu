// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package presentation

import "git.stormux.org/storm/cthulhu/internal/atspi"

// DocumentVisualLineForSpeech coalesces native fragments without losing inline
// link roles. The returned copy is for speech only: braille and activation keep
// the original objects and offsets. SourceContexts retains the privacy evidence.
func DocumentVisualLineForSpeech(line atspi.DocumentLine) atspi.DocumentLine {
	return DocumentVisualLineForSpeechWithOptions(line, DefaultOptions())
}

func DocumentVisualLineForSpeechWithOptions(line atspi.DocumentLine, options Options) atspi.DocumentLine {
	reading := readingOptions(options)
	result := line
	result.Contents = nil
	var previous atspi.ObjectID
	var heading *atspi.Snapshot
	for i, content := range line.Contents {
		snapshot := content.Snapshot
		var semantic atspi.ObjectID
		if snapshot.Role == "heading" && heading == nil {
			copy := snapshot
			heading = &copy
		}
		ancestors := snapshot.BrailleContext
		if i < len(line.SourceContexts) {
			ancestors = line.SourceContexts[i]
		}
		if snapshot.Role == "link" {
			semantic = snapshot.ID()
		}
		for _, ancestor := range ancestors {
			if ancestor.Role == "heading" && heading == nil {
				copy := ancestor
				heading = &copy
			}
			if ancestor.Role == "link" && !semantic.Valid() {
				snapshot, semantic = ancestor, ancestor.ID()
			}
		}
		// Retain an item with a popup hint as its own run, so that
		// coalescing plain spans cannot lose it or attach it to other text.
		// Headings are presented through the separate heading marker below.
		if !semantic.Valid() && !reading.OnlySpeakDisplayedText && snapshot.Role != "heading" && presentsPopupState(snapshot) {
			semantic = snapshot.ID()
		}
		// An image keeps its role instead of reading like the words beside it.
		if !semantic.Valid() && snapshot.Role == "image" {
			semantic = snapshot.ID()
		}
		value := content.RawText
		if value == "" {
			value = content.Text
		}
		if len(result.Contents) > 0 && semantic == previous {
			last := &result.Contents[len(result.Contents)-1]
			last.Text += content.Separator + value
			last.RawText = last.Text
			last.Snapshot.Misspelled = last.Snapshot.Misspelled || content.Snapshot.Misspelled
			last.Snapshot.GrammarError = last.Snapshot.GrammarError || content.Snapshot.GrammarError
		} else {
			if !semantic.Valid() {
				// Plain spans share a text run; their container is not a role cue.
				snapshot.Role = "static"
				snapshot.HasPopup = false
			}
			snapshot.Misspelled = content.Snapshot.Misspelled
			snapshot.GrammarError = content.Snapshot.GrammarError
			result.Contents = append(result.Contents, atspi.DocumentContent{Snapshot: snapshot, Text: value, RawText: value})
		}
		previous = semantic
	}
	if heading != nil {
		heading.Name, heading.Text = "", ""
		marker := atspi.DocumentContent{Snapshot: *heading}
		if reading.SpeakRoleBeforeContent {
			result.Contents = append([]atspi.DocumentContent{marker}, result.Contents...)
		} else {
			result.Contents = append(result.Contents, marker)
		}
	}
	return result
}
