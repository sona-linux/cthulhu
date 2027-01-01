// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
)

// A submission can clear an entry before its message appears in a transcript.
// Do not mistake that clear for an editing command. Unknown input/caret data,
// other controls and selected-text replacement keep their existing feedback.
//
// Rich-text composers (chat clients) clear a paragraph inside the focused
// editor rather than the editor itself, and a busy browser can deliver that
// clear after later keys, so a recent plain Enter also counts.
func (state *eventLoopState) submittedTextClear(event atspi.Event, activity input.Activity) bool {
	source := event.Source
	entry := source.ID() == state.focusedID && (source.Role == "text" || source.Role == "entry")
	composer := source.EditableRoot.Valid() && source.EditableRoot == state.focusedID &&
		(source.Role == "paragraph" || source.Role == "section")
	if event.Type != atspi.TextDeletedEvent || event.Payload == "" || event.Detail1 != 0 ||
		!(activity.PlainEnter && activity.Sequence != 0 || activity.RecentPlainEnter && activity.Intent != input.DeleteIntent) ||
		!atspi.IsEchoEditField(source) || !entry && !composer || source.Autocomplete || source.LiveRegion ||
		!source.TextCaretKnown || source.BrailleCaret != 0 ||
		source.BrailleLineStart != 0 || source.Text != "" || source.TextBeforeCaret != "" || source.BrailleLine != "" ||
		source.SelectionEnd > source.SelectionStart {
		return false
	}
	if state.selection.id == source.ID() && state.selection.end > state.selection.start {
		return false
	}
	// Some providers report selection removal before the deletion itself.
	return state.selectionCaretID != source.ID() || state.selectionCaretSequence != activity.Sequence
}
