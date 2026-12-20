// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/review"
)

// filterNavigationAndNames runs after selected-tab presentation and before
// autocomplete, terminal coalescing, or focus/text presentation.
func (handler *accessibilityEventHandler) filterNavigationAndNames(event atspi.Event, activity input.Activity, intent input.Intent) bool {
	state := handler.state
	logger := handler.logger
	browser := handler.browser
	ownedAutocompletePopup := state.ownedAutocompletePopup
	// A suggestion popup may clear the entry's native focused bit.
	// Preserve user edits in the owned entry, but reject background
	// URL rewrites unless input confirms an edit in the owned entry.
	if isTextChangeEvent(event.Type) && event.Source.Autocomplete &&
		(event.Source.ID() != state.focusedID ||
			intent != input.TypingIntent && intent != input.DeleteIntent &&
				activity.Clipboard != input.PasteAction && activity.Clipboard != input.CutAction) {
		logger.Debug("skipped autocomplete text change without owned edit", "type", event.Type)
		return true
	}
	if browser != nil && event.Type == atspi.CaretEvent && !event.Source.Editable &&
		state.current.Editable && event.Source.ID() != state.current.ID() &&
		!(browser.ready && browser.mode == review.BrowseMode) {
		// Chromium can deliver a queued document caret after focus has
		// moved to the address bar or an entry. It must not reacquire
		// browse grabs while the user is typing in that control.
		logger.Debug("skipped document caret after editable focus", "role", event.Source.Role)
		return true
	}
	if handler.titles.accessible(event) {
		return true
	}
	if isBrowserUINameNoise(event, state.current) {
		logger.Debug("skipped browser UI name event", "type", event.Type, "role", event.Source.Role)
		return true
	}
	if event.Type == atspi.AccessibleNameEvent && event.Source.Role == "table cell" &&
		(!event.Source.GUITable || event.Source.ID() != state.focusedID && event.Source.ID() != state.managedDescendantID ||
			sameManagedDescendant(event.Source, state.current)) {
		// Ignore unchanged or background cells, including relative timestamps
		// in old feed rows. A reused current row needs its new content read.
		logger.Debug("skipped table cell name event")
		return true
	}
	// Python presents ordinary name changes only for the locus of focus.
	// Containers and status bars can rename on every file selection;
	// presenting those updates would interrupt the focused file name.
	// Thunar's unnamed-panel selection fallback is handled above.
	if event.Type == atspi.AccessibleNameEvent &&
		!event.Source.LiveRegion && event.Source.ID() != state.focusedID &&
		!(presentsReusedRow(event.Source) && event.Source.ID() == state.managedDescendantID) {
		logger.Debug("skipped name change outside focused object", "role", event.Source.Role)
		return true
	}
	if browser != nil && browser.suppressNavigationEcho(event) {
		logger.Debug("skipped structural navigation echo", "type", event.Type, "role", event.Source.Role)
		return true
	}
	otherDocument := browser != nil && eventInOtherDocument(event, browser.document)
	foreignDialog := browser != nil && browser.eventInForeignDialog(event)
	pendingTabFocus := browser != nil && isFocusGainEvent(event) && browser.pendingTabFocus(browser.RecentInput())
	retainBrowseCaret := browser != nil && browser.ready && browser.mode == review.BrowseMode &&
		event.Type != atspi.WindowActivatedEvent && !isMenuRole(event.Source.Role) &&
		isFocusEvent(event.Type) && !event.Source.Editable && !foreignDialog && !otherDocument && !pendingTabFocus &&
		(!atspi.IsWebDocumentRole(event.Source.Role) || event.Source.ID() == browser.document) &&
		(atspi.IsWebDocumentRole(event.Source.Role) || !event.Source.Focusable ||
			intent == input.LineIntent || intent == input.WordIntent || intent == input.CharacterIntent)
	if retainBrowseCaret {
		// Chromium can re-emit its retained DOM focus after native caret
		// movement. Python keeps the independent browse caret in this case;
		// following the delayed focus would briefly release the browse grabs
		// and reset structural navigation to the old focused object.
		logger.Debug("skipped retained browser focus during caret navigation", "role", event.Source.Role)
		return true
	}
	if browser != nil && isFocusEvent(event.Type) && !ownedAutocompletePopup(event) {
		if isFocusGainEvent(event) && browser.document.Valid() && (otherDocument || foreignDialog) && handler.objectReview != nil {
			handler.objectReview.SuspendDocument(event.Source.ID())
		}
		browser.nativeButtonFocus(isFocusGainEvent(event) && (event.Source.Role == "button" || event.Source.Role == "push button" || event.Source.Role == "toggle button"))
		browser.focusProcess = event.Source.ApplicationProcess
		browser.follow(event.Source.ID())
	} else if browser != nil && event.Type == atspi.CaretEvent && !event.Source.Editable {
		browser.followCaret(event.Source.ID())
	}
	return false
}
