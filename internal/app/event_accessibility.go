// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/notification"
	"git.stormux.org/storm/cthulhu/internal/presentation"
	"git.stormux.org/storm/cthulhu/internal/review"
)

// accessibilityEventHandler handles native events on the event-loop goroutine.
// A return drops or consumes this event; the select loop then receives the next.
type accessibilityEventHandler struct {
	state                 *eventLoopState
	titles                *windowTitleController
	logger                *slog.Logger
	speech                speechEnqueuer
	adapter               Adapter
	objectReview          *review.Worker
	browser               *browserModeController
	inputSource           any
	focusGate             *focusGate
	notifications         *notification.Presenter
	live                  *liveSettings
	brailleOutput         brailleFrameEnqueuer
	foreground            foregroundMonitor
	debounce              time.Duration
	clearOwnedFocus       func()
	syncForeground        func()
	flushTerminalDeletion func()
	speak                 func(atspi.Event, ...input.Intent)
	messaging             *messagingController
	webScripts            *webScriptController
	wineReview            *wineReviewFocusController
}

func (handler *accessibilityEventHandler) handle(event atspi.Event) {
	state := handler.state
	logger := handler.logger
	speech := handler.speech
	adapter := handler.adapter
	browser := handler.browser
	inputSource := handler.inputSource
	focusGate := handler.focusGate
	notifications := handler.notifications
	live := handler.live
	brailleOutput := handler.brailleOutput
	foreground := handler.foreground
	debounce := handler.debounce
	syncForeground := handler.syncForeground
	flushTerminalDeletion := handler.flushTerminalDeletion
	speak := handler.speak
	webScripts := handler.webScripts
	ownedAutocompletePopup := state.ownedAutocompletePopup
	if focusGate.Locked() {
		return
	}
	if event.Type == atspi.MouseButtonEvent {
		state.pending.clear()
		if browser != nil {
			browser.pointerInput()
			if browser.document.Valid() && handler.objectReview != nil {
				// A button press hands navigation back to the application
				// even when its native focus stays on the same object.
				handler.objectReview.SuspendDocument(handler.objectReview.Focus())
			}
		}
		logger.Debug("released virtual caret for pointer input")
		return
	}
	if overflow := adapter.Overflow(); overflow > state.lastOverflow {
		logger.Warn("AT-SPI event queue overflow", "dropped_events", overflow-state.lastOverflow)
		state.lastOverflow = overflow
	}
	if logger.Enabled(context.Background(), slog.LevelDebug) {
		logger.Debug("received accessibility event",
			"type", event.Type,
			"native_type", event.NativeType,
			"application", event.Source.ApplicationName,
			"bus", event.Source.BusName,
			"source_path", event.Source.Path,
			"origin_path", event.OriginPath,
			"window_bus", event.Window.BusName,
			"window_path", event.Window.Path,
			"window_recovered", event.WindowRecovered,
			"focus_outside_document", event.FocusOutsideDocument.Path,
			"role", event.Source.Role,
			"focused", event.Source.Focused,
			"browser_tab", event.Source.BrowserTab,
			"selected", event.Source.Selected,
			"checked", event.Source.Checked,
			"radio_group_name", event.Source.RadioGroupName,
			"prompt_message_present", event.Source.Text != "" && (event.Source.Role == "frame" || event.Source.Role == "alert") || event.WindowMessage != "",
			"snapshot_duration", event.SnapshotDuration,
			"editable", event.Source.Editable,
			"editable_root", event.Source.EditableRoot.Path,
			"read_only_combo", event.Source.ReadOnlyCombo.Path,
			"autocomplete", event.Source.Autocomplete,
			"autocomplete_popup", event.Source.AutocompletePopup,
			"event_detail1", event.Detail1,
			"native_caret_known", event.Source.TextCaretKnown,
			"native_caret_offset", event.Source.BrailleCaret,
			"native_line_start", event.Source.BrailleLineStart,
			"character_count", event.Source.CharacterCount,
			"selection_start", event.Source.SelectionStart,
			"selection_end", event.Source.SelectionEnd)
	}
	// An ignored application gets no exceptions: not announcements, alerts,
	// chat messages or background progress, whether or not it has focus.
	ignored := live.ignoresSource(event.Source)
	if ignored && event.Type == atspi.AnnouncementEvent {
		return
	}
	if event.Type == atspi.AnnouncementEvent {
		// Announcements are explicit requests to speak from providers that
		// may never own focus or the foreground window. Present them before
		// any ownership gating, and never let them move focus state.
		handler.presentAnnouncement(event)
		return
	}
	syncForeground()
	if handler.handleWindowSwitcher(event) {
		return
	}
	if !ignored && handler.messaging.handle(event) {
		return
	}
	notification := !ignored && eventBypassesXTermHandoff(event)
	if handler.wineReview != nil && handler.wineReview.owns(state.current.ID()) && !notification {
		return
	}
	ownedTooltip := event.Type == atspi.ShowingStateEvent && event.Source.Role == "tool tip" &&
		state.owner.applicationBus != "" && state.owner.applicationBus == event.Source.BusName &&
		event.Foreground.Epoch == state.foregroundState.Epoch
	if !ignored && webScripts.handle(event) {
		return
	}
	if !ignored && handler.handleProgressBar(event) {
		return
	}
	ending := event.Type == atspi.DefunctStateEvent || event.Type == atspi.WindowDestroyedEvent || event.Type == atspi.WindowDeactivatedEvent
	if foreground != nil && !notification &&
		(event.Foreground.Epoch != state.foregroundState.Epoch ||
			event.ForegroundMismatch && !ending && !ownedAutocompletePopup(event) && !ownedTooltip) {
		if event.Type == atspi.WindowActivatedEvent {
			check := event.ForegroundCheck
			client := event.Foreground.Client
			logger.Debug("ignored accessibility event outside X11 foreground", "type", event.Type,
				"bus", event.Window.BusName, "window_path", event.Window.Path,
				"x_window", client.Window, "epoch", event.Foreground.Epoch,
				"current_epoch", state.foregroundState.Epoch, "reason", check.Reason,
				"x_pid", client.PID, "x_property_pid", client.PropertyPID, "accessible_pid", check.AccessiblePID,
				"active", check.Active, "showing", check.Showing, "iconified", check.Iconified,
				"accessible_bounds", check.Bounds,
				"x_bounds", [4]int{client.X, client.Y, client.Width, client.Height},
				"x_outer_bounds", [4]int{client.OuterX, client.OuterY, client.OuterWidth, client.OuterHeight},
				"x_frame_bounds", [4]int{client.FrameX, client.FrameY, client.FrameWidth, client.FrameHeight})
		} else {
			logger.Debug("ignored accessibility event outside X11 foreground", "type", event.Type,
				"bus", event.Window.BusName, "window_path", event.Window.Path,
				"x_window", state.foregroundState.Client.Window, "epoch", event.Foreground.Epoch)
		}
		return
	}
	var applicationSuppressed bool
	event, applicationSuppressed = handler.prepareApplicationEvent(event)
	if applicationSuppressed {
		return
	}
	if handler.handleLifecycle(event) {
		return
	}
	if !ignored && handler.handleSpelling(event) {
		return
	}
	if state.staleTableRowFocus(event) {
		logger.Debug("skipped stale table row focus", "type", event.Type, "role", event.Source.Role)
		return
	}
	if ignored && !isFocusGainEvent(event) {
		return
	}
	consumed := handler.acceptFocusOwnership(event, notification)
	if focusGate != nil && isFocusGainEvent(event) && !notification && state.owner.applicationBus == event.Source.BusName {
		focusGate.bypass.observeApplication(event.Source.BusName)
	}
	if isFocusGainEvent(event) && !notification && live != nil && live.onApplication != nil &&
		state.owner.applicationBus == event.Source.BusName && state.owner.window == eventWindow(event) {
		application := handler.titles.applicationForEvent(event)
		live.onApplication(application)
	}
	if event.Type == atspi.WindowActivatedEvent && state.owner.window == eventWindow(event) {
		handler.titles.activated(event)
	}
	if consumed {
		return
	}
	if notifications != nil {
		message, speechMessages, handled, save := notificationEvent(event)
		if save {
			notifications.Save(message)
		}
		if handled {
			presentNotifications(speech, speechMessages)
			return
		}
		if save {
			speak(event)
			return
		}
	}
	if handler.handleTooltip(event) {
		return
	}
	activity := recentInput(inputSource)
	if inputSource == nil && browser != nil {
		activity = browser.RecentInput()
	}
	intent := activity.Intent
	if event.Type == atspi.CaretEvent && (event.Source.EditableRoot.Valid() || event.Source.Role == "password text") && state.focusedID.Valid() &&
		!belongsToFocusedEditor(event.Source, state.focusedID) {
		logger.Debug("skipped caret outside focused editor", "role", event.Source.Role)
		return
	}
	if (event.Type == atspi.CaretEvent || isTextChangeEvent(event.Type)) && !state.focusedID.Valid() && fillsUnfocusedField(event.Source) {
		// A new window sets up its fields before any control has focus.
		logger.Debug("skipped field setup before focus", "type", event.Type, "role", event.Source.Role)
		return
	}
	if isTextChangeEvent(event.Type) && event.Source.Editable &&
		event.Source.Role != "terminal" && !event.Source.LiveRegion && state.focusedID.Path != "" &&
		!belongsToFocusedEditor(event.Source, state.focusedID) && event.Source.ID() != state.managedDescendantID {
		// Settings pages initialize editable number fields while focus
		// remains in their navigation tree. These are not user edits.
		logger.Debug("skipped text change outside focused editor", "type", event.Type, "role", event.Source.Role)
		return
	}
	if event.Type == atspi.CaretEvent && !event.Source.Editable && !activity.Selecting &&
		state.focusedID.Path != "" && isFocusCaretControl(state.current.Role) &&
		(intent == input.NoIntent || intent == input.OtherIntent) &&
		presentation.EventText(event) == "\ufffc" {
		// Gecko can move a containing panel's caret to an embedded
		// control just after Tab. Preserve the control's focus, speech,
		// and braille rather than adopting that object's placeholder.
		logger.Debug("skipped embedded-object caret after control focus", "role", event.Source.Role)
		return
	}
	if handler.handleBrowserTab(event, activity) {
		return
	}
	if shouldPresentFileManagerStatus(event, state.current, state.owner, intent) {
		status := strings.TrimSpace(event.Source.Name)
		if state.lastFileManagerStatusWindow != state.owner.window || status != state.lastFileManagerStatus {
			state.lastFileManagerStatusWindow, state.lastFileManagerStatus = state.owner.window, status
			speech.Enqueue(speechRequest{Text: status, Role: "status bar", Cause: event.Type})
			if brailleOutput != nil {
				brailleOptions := config.DefaultSettings().Braille
				textAttributes := config.DefaultTextAttributes()
				if live != nil {
					settings := live.Load()
					brailleOptions, textAttributes = settings.Braille, settings.TextAttributes
				}
				brailleOutput.EnqueueFrame(brailleFocusFrameWithOptions(event.Source, brailleOptions, textAttributes))
			}
		}
		return
	}
	if handler.filterNavigationAndNames(event, activity, intent) {
		return
	}
	event, autocompleteRequest, autocompleteConsumed := handler.handleAutocomplete(event, activity, intent)
	if autocompleteConsumed {
		return
	}
	flushTerminalRepaint := func() {
		if state.pending.terminalRepaint.event.Type == "" {
			return
		}
		deleted := state.pending.terminalRepaint.deleted
		pending, _ := state.pending.terminalRepaint.take()
		if deleted {
			logger.Debug("dropped deleted terminal repaint", "role", pending.Source.Role)
			return
		}
		if isTrivialTerminalRepaint(pending) {
			logger.Debug("dropped trivial terminal repaint fragment", "role", pending.Source.Role)
			return
		}
		speak(pending)
	}
	replacedDeletion := false
	if state.pending.terminalDeletion.event.Type != "" && event.Type != atspi.CaretEvent {
		pendingDeletion := state.pending.terminalDeletion.event
		// A user edit at the caret is confirmation speech, not repaint
		// churn: never coalesce it away or drop it behind a following
		// deletion. It flushes like any other pending deletion.
		userDeletion := state.pending.terminalDeletion.intent == input.DeleteIntent
		sameTerminal := event.Source.Role == "terminal" &&
			event.Source.Path != "" &&
			event.Source.Path == pendingDeletion.Source.Path &&
			event.Source.BusName == pendingDeletion.Source.BusName
		isReplacement := event.Type == atspi.TextInsertedEvent && sameTerminal && !userDeletion &&
			terminalReplacementOverlap(pendingDeletion, event)
		if isReplacement {
			replacedDeletion = true
			state.pending.terminalDeletion.clear()
			logger.Debug("coalesced terminal deletion with following insertion", "role", event.Source.Role)
		} else if !(event.Type == atspi.TextDeletedEvent && sameTerminal && !userDeletion &&
			(shouldIgnoreTerminalScrollback(event) || terminalReplacementOverlap(pendingDeletion, event))) {
			// An overlapping deletion from the same terminal is part of the same
			// repaint burst. It is handled below: scroll shifts return
			// early, anything else replaces the pending deletion. Either
			// way the pending deletion must not flush early, or the burst
			// speaks the text it is about to rewrite.
			flushTerminalDeletion()
		}
	}
	if state.pending.terminalFocus.event.Type != "" {
		if event.Type == atspi.TextInsertedEvent &&
			event.Source.Path != "" &&
			event.Source.Path == state.pending.terminalFocus.event.Source.Path {
			state.pending.terminalFocus.clear()
			logger.Debug("coalesced terminal focus with following insertion", "role", event.Source.Role)
		} else if isFocusEvent(event.Type) {
			state.pending.terminalFocus.clear()
		}
	}
	if handler.acceptFocusedEvent(event, activity) {
		return
	}
	if handler.deferBrowserButtonName(event, activity) {
		return
	}
	if handler.handleSelectionAndClipboard(event, activity, intent) {
		return
	}
	if handler.handleCaret(event, activity, intent) {
		return
	}
	state.pending.caret.clear()
	if isFocusEvent(event.Type) && event.Source.Role == "terminal" {
		state.pending.terminalFocus.schedule(event, input.NoIntent, debounce)
		return
	}
	if event.Type == atspi.TextDeletedEvent && event.Source.Role == "terminal" {
		if state.pending.terminalRepaint.event.Type != "" && !shouldIgnoreTerminalScrollback(event) {
			if !isUserTerminalDeletion(event, intent) &&
				terminalReplacementOverlap(state.pending.terminalRepaint.event, event) {
				// The held repaint's region is being deleted. Mark it
				// deleted rather than clearing it: a replacement
				// insertion (the usual repaint pair) revives it under
				// its first deadline, while a deletion with no
				// replacement is dropped at flush instead of speaking
				// text that is already gone.
				state.pending.terminalRepaint.deleted = true
			} else {
				flushTerminalRepaint()
			}
		}
		if shouldIgnoreTerminalScrollback(event) {
			logger.Debug("skipped terminal scrollback deletion", "role", event.Source.Role)
			return
		}
		deletionIntent := input.NoIntent
		if isUserTerminalDeletion(event, intent) {
			deletionIntent = input.DeleteIntent
		}
		state.pending.terminalDeletion.schedule(event, deletionIntent, terminalMutationDebounce)
		return
	}
	// Latest wins for in-place terminal repaints: hold the insertion
	// briefly so a newer rewrite of the same region replaces it before
	// either speaks. A rewrite of a different region, or appended output
	// from the same terminal, first flushes the held repaint in order.
	if isLatestWinsTerminalRepaint(event, intent, replacedDeletion) {
		if state.pending.terminalRepaint.event.Type != "" &&
			!terminalReplacementOverlap(state.pending.terminalRepaint.event, event) {
			flushTerminalRepaint()
		}
		state.pending.terminalRepaint.coalesceTerminalRepaint(event)
		logger.Debug("queued latest-wins terminal repaint", "role", event.Source.Role)
		if autocompleteRequest.Text != "" {
			speech.Enqueue(autocompleteRequest)
		}
		return
	}
	if event.Type == atspi.TextInsertedEvent && event.Source.Role == "terminal" &&
		state.pending.terminalRepaint.event.Type != "" &&
		event.Source.Path != "" &&
		event.Source.Path == state.pending.terminalRepaint.event.Source.Path &&
		event.Source.BusName == state.pending.terminalRepaint.event.Source.BusName {
		flushTerminalRepaint()
	}
	speak(event)
	if autocompleteRequest.Text != "" {
		speech.Enqueue(autocompleteRequest)
	}
}

// Thunar and PCManFM can leave AT-SPI focus on a file-view panel while arrowing
// through icons. The status-bar name is then the only changing accessible text
// for the selection. A normally focused file item keeps its own presentation.
func shouldPresentFileManagerStatus(event atspi.Event, current atspi.Snapshot, owner windowOwner, intent input.Intent) bool {
	if event.Type != atspi.AccessibleNameEvent || event.Source.Role != "status bar" ||
		!strings.EqualFold(event.Source.ApplicationName, "thunar") &&
			!strings.EqualFold(event.Source.ApplicationName, "pcmanfm") ||
		strings.TrimSpace(event.Source.Name) == "" ||
		!owner.window.Valid() || event.Window != owner.window ||
		event.Source.BusName != owner.applicationBus {
		return false
	}
	if intent != input.LineIntent && intent != input.CharacterIntent && intent != input.WordIntent {
		return false
	}
	return current.Role == "panel" || current.Role == "directory pane" ||
		current.Role == "tree table" && current.Name == "" ||
		current.Role == "table cell" && current.Name == ""
}
