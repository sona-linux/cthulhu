// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"slices"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/braille"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/presentation"
	"git.stormux.org/storm/cthulhu/internal/review"
)

// A provider can deliver an old cell's focus/active-descendant claim after a
// selection query has already established the new row. Do not let that claim
// roll back speech, review, or braille ownership. Container-normalized focus
// remains authoritative, including the unselected initial GTK row.
func (state *eventLoopState) staleTableRowFocus(event atspi.Event) bool {
	source, current := event.Source, state.current
	if source.Role != "table cell" || !source.GUITable || source.Focused || source.Selected ||
		current.Role != "table cell" || !current.GUITable || !(current.Focused || current.Selected) ||
		!source.TablePositionKnown || !current.TablePositionKnown || source.TableRowIndex == current.TableRowIndex {
		return false
	}
	table := atspi.NewObjectID(source.BusName, source.TablePath)
	if !table.Valid() || table != state.managedContainerID ||
		current.ID() != state.managedDescendantID || current.BusName != source.BusName || current.TablePath != source.TablePath {
		return false
	}
	return event.Type == atspi.ActiveDescendantEvent && event.OriginPath == table.Path ||
		(event.Type == atspi.FocusEvent || event.Type == atspi.FocusedStateEvent && event.Detail1 != 0) &&
			event.OriginPath == source.Path
}

func (handler *accessibilityEventHandler) acceptFocusedEvent(event atspi.Event, activity input.Activity) bool {
	state := handler.state
	logger := handler.logger
	objectReview := handler.objectReview
	browser := handler.browser
	brailleOutput := handler.brailleOutput
	live := handler.live
	// Native state-only captures omit key binding lookup. Preserve the owned
	// values so GTK's following focus event compares against the same metadata
	// and does not replay the just-announced state sound and label.
	if isStateChangeEvent(event.Type) && event.Source.ID() == state.current.ID() &&
		event.Source.Role == state.current.Role && event.Source.Mnemonic == "" && event.Source.Accelerator == "" {
		event.Source.Mnemonic, event.Source.Accelerator = state.current.Mnemonic, state.current.Accelerator
	}
	// Compare with the owned focus snapshot, not the last speech request:
	// a state/value update can intervene between two toolkit focus events.
	// Still refresh review and braille below before suppressing presentation.
	managedSelectionFocus := isFocusGainEvent(event) && state.managedDescendantID.Valid() &&
		event.Source.ID() == state.managedDescendantID && sameSelectionItem(event.Source, state.current)
	duplicateFocus := (event.Type == atspi.FocusEvent || event.Type == atspi.FocusedStateEvent && event.Detail1 != 0) &&
		event.Source.Role != "terminal" && !presentsReusedRow(event.Source) &&
		!(state.pendingPromptWindow.Valid() && event.Window == state.pendingPromptWindow) &&
		((state.focusedID.Valid() && event.Source.ID() == state.focusedID &&
			event.Source.ID() == state.current.ID()) || managedSelectionFocus) &&
		presentation.FocusTextWithOptions(event.Source, state.presentationOptions) == presentation.FocusTextWithOptions(state.current, state.presentationOptions) &&
		slices.Equal(presentation.SoundCues(event.Source, state.presentationOptions), presentation.SoundCues(state.current, state.presentationOptions))
	if isFocusEvent(event.Type) {
		if !duplicateFocus {
			state.pending.browserButtonName.clear()
		}
		focusID := event.Source.ID()
		if isFocusGainEvent(event) && state.pending.terminalRepaint.event.Source.ID() != focusID {
			state.pending.terminalRepaint.clear()
		}
		if isFocusGainEvent(event) {
			state.focusCaretID = focusID
			state.focusCaretSequence = activity.Sequence
			if atspi.IsWebDocumentRole(event.Source.Role) && focusID != state.focusedPage {
				state.focusedPage, state.pageSequence = focusID, activity.Sequence
			}
		} else {
			state.focusCaretID = atspi.ObjectID{}
		}
		if focusID != state.managedContainerID && focusID != state.managedDescendantID {
			state.managedContainerID = atspi.ObjectID{}
			state.managedDescendantID = atspi.ObjectID{}
		}
		// GTK table focus is normalized to its selected cell by the native
		// adapter. Retain the captured table owner before the first arrow
		// move, even when no container focus event reached this loop.
		if event.Source.Role == "table cell" && event.Source.GUITable {
			tableID := atspi.NewObjectID(event.Source.BusName, event.Source.TablePath)
			if tableID.Valid() {
				state.managedContainerID = tableID
				state.managedDescendantID = focusID
				state.showRow(tableID, event.Source, activity.InputSequence)
			}
		}
		state.focusedID = focusID
		state.selection.reset(event.Source)
		if objectReview != nil {
			if isFocusGainEvent(event) {
				// Echo filters already ran: this focus is presented as real, so
				// document commands issued before the input behind it retire.
				objectReview.HandOffFocus(event.Source.ID())
			} else {
				objectReview.SyncFocus(event.Source.ID())
			}
		}
	} else if isManagedDescendantEvent(event.Type) {
		containerID := atspi.NewObjectID(event.Source.BusName, event.OriginPath)
		descendantID := event.Source.ID()
		if event.Source.Defunct || event.Source.Role == "invalid" || descendantID.Path == "" {
			logger.Debug("skipped invalid managed descendant", "type", event.Type)
			return true
		}
		if state.followRebuiltList(event, containerID) {
			logger.Debug("followed rebuilt list", "type", event.Type, "role", event.Source.Role)
			if objectReview != nil {
				objectReview.SyncFocus(descendantID)
			}
		}
		if state.focusedID.Path == "" ||
			(containerID != state.focusedID && descendantID != state.focusedID && containerID != state.managedContainerID) {
			logger.Debug("skipped managed descendant outside focused object", "type", event.Type, "role", event.Source.Role)
			return true
		}
		if containerID == state.managedContainerID && descendantID == state.managedDescendantID &&
			(!presentsReusedRow(event.Source) || sameManagedDescendant(event.Source, state.current)) {
			logger.Debug("skipped unchanged managed descendant", "type", event.Type, "role", event.Source.Role)
			return true
		}
		state.managedContainerID = containerID
		state.managedDescendantID = descendantID
		// Focus and braille still move to the replacement below.
		duplicateFocus = state.showRow(containerID, event.Source, activity.InputSequence)
		if event.Type == atspi.SelectionChangedEvent && sameSelectionItem(event.Source, state.current) {
			logger.Debug("skipped selection already presented by focus", "role", event.Source.Role)
			return true
		}
	} else if event.Type == atspi.SelectedStateEvent && !event.Source.Selected &&
		(event.Source.Role == "tree item" || event.Source.Role == "list item") &&
		state.managedDescendantID.Valid() && event.Source.ID() != state.managedDescendantID {
		logger.Debug("skipped deselected previous managed descendant", "role", event.Source.Role)
		return true
	} else if (isStateChangeEvent(event.Type) || isValueChangeEvent(event.Type)) &&
		(state.focusedID.Path == "" || event.Source.ID() != state.focusedID) {
		logger.Debug("skipped event outside focused object", "type", event.Type, "role", event.Source.Role)
		return true
	}
	// Row focus announces selection only when selected. A focus snapshot can
	// already contain the cleared state (for example Escape on a Mozilla
	// attachment), but it has not announced that deselection to the user.
	if event.Type == atspi.SelectedStateEvent && event.Source.Selected && sameSelectionItem(event.Source, state.current) {
		logger.Debug("skipped selected state already presented by focus", "role", event.Source.Role)
		return true
	}
	// Keep native focus on the editor, but present the paragraph which owns
	// its current caret/selection. Leaving that editor immediately revokes
	// this relationship; no extra mutable ownership state is retained.
	if belongsToFocusedEditor(event.Source, state.focusedID) &&
		(isTextChangeEvent(event.Type) || event.Type == atspi.CaretEvent || event.Type == atspi.TextSelectionChangedEvent) {
		state.setCurrent(event.Source)
	}
	state.observeTableCaret(event)
	if isFocusEvent(event.Type) || isManagedDescendantEvent(event.Type) ||
		event.Type == atspi.AccessibleNameEvent && presentsReusedRow(event.Source) &&
			event.Source.ID() == state.managedDescendantID ||
		(event.Source.Path != "" && event.Source.ID() == state.focusedID) {
		state.setCurrent(event.Source)
	}
	if isTextChangeEvent(event.Type) {
		if !speaksTextChanges(event.Source) && !event.Source.LiveRegion {
			logger.Debug("skipped text change outside editable content", "type", event.Type, "role", event.Source.Role)
			return true
		}
		if !event.Source.LiveRegion {
			state.textChangeCaret = newTextChangeCaret(event.Source, activity)
		}
	}
	if event.Type == atspi.CaretEvent && browser != nil && browser.ready && !event.Source.Editable {
		state.setCurrent(event.Source)
	}
	if brailleOutput != nil && (isFocusGainEvent(event) ||
		isManagedDescendantEvent(event.Type) || event.Type == atspi.CaretEvent ||
		event.Type == atspi.AccessibleNameEvent &&
			(event.Source.ID() == state.focusedID || presentsReusedRow(event.Source)) ||
		event.Type == atspi.TextSelectionChangedEvent && event.Source.TextCaretKnown ||
		isStateChangeEvent(event.Type) || isValueChangeEvent(event.Type) ||
		isTextChangeEvent(event.Type) && speaksTextChanges(event.Source)) &&
		event.Source.ID() == state.current.ID() {
		source := event.Source
		if (isStateChangeEvent(event.Type) || isValueChangeEvent(event.Type)) &&
			!source.TextCaretKnown && source.ID() == state.brailleSnapshot.ID() {
			source.TextCaretKnown = state.brailleSnapshot.TextCaretKnown
			source.BrailleLine = state.brailleSnapshot.BrailleLine
			source.BrailleLineStart = state.brailleSnapshot.BrailleLineStart
			source.BrailleCaret = state.brailleSnapshot.BrailleCaret
		}
		if len(source.BrailleContext) == 0 && source.ID() == state.brailleSnapshot.ID() {
			source.BrailleContext = state.brailleSnapshot.BrailleContext
		}
		state.brailleSnapshot = source
		brailleOptions := config.DefaultSettings().Braille
		textAttributes := config.DefaultTextAttributes()
		if live != nil {
			settings := live.Load()
			brailleOptions, textAttributes = settings.Braille, settings.TextAttributes
		}
		frame := brailleFocusFrameWithOptions(source, brailleOptions, textAttributes)
		if browser != nil && browser.ready && browser.mode == review.BrowseMode && !source.Editable &&
			objectReview != nil && browser.document.Valid() && source.Role != "password text" {
			focus := objectReview.Focus()
			frame.Document = &braille.DocumentRoute{Epoch: objectReview.DocumentEpoch(), FocusBus: focus.BusName, FocusPath: focus.Path,
				DocumentBus: browser.document.BusName, DocumentPath: browser.document.Path}
		}
		brailleOutput.EnqueueFrame(frame)
	}
	if duplicateFocus {
		logger.Debug("skipped unchanged accessible focus", "type", event.Type, "role", event.Source.Role)
	}
	return duplicateFocus
}
