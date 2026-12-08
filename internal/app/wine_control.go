// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"slices"
	"strings"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/presentation"
	"git.stormux.org/storm/cthulhu/internal/remote"
)

// wineControlSnapshot retains protocol semantics until the native presentation
// policy has chosen wording and cues. It never creates a native object identity
// or moves focus; the Wine event presenter owns focus and password filtering.
func wineControlSnapshot(event remote.AccessibleEvent) atspi.Snapshot {
	role := event.Role
	if strings.EqualFold(role, "client") {
		role = ""
	}
	if mapped, ok := wineLegacyRoles[role]; ok {
		role = mapped
	}
	states := strings.Split(event.States, ", ")
	has := func(state string) bool { return slices.Contains(states, state) }
	radio := role == "radio button" || role == "radio menu item"
	snapshot := atspi.Snapshot{
		Name: event.Name, Role: role, Description: event.Description,
		SensitiveKnown: true, Sensitive: !has("unavailable"),
		Checkable:     has("checked") || has("not checked") || has("half checked"),
		Checked:       has("checked") || has("pressed") || has("selected") && radio,
		Indeterminate: has("half checked"),
		Expandable:    has("expanded") || has("collapsed"), Expanded: has("expanded"),
		ReadOnly: has("read only") || event.Role == "read only edit", Selected: has("selected"),
		PositionInSet: int(event.Position), SetSize: int(event.Count),
	}
	value := event.Value
	if wineProtected(event) {
		value = ""
		if role == "entry" || role == "password text" {
			snapshot.Role = "password text"
			if snapshot.Description == "password" {
				snapshot.Description = ""
			}
		}
	} else if value == "" && wineEditorRaw(event.States) && wineEditorKind(event.States) == wineEditorFocus {
		value = i18n.T("blank")
	}
	switch role {
	case "combo box", "spin button", "dial", "progress bar", "scroll bar", "slider", "split pane":
		snapshot.ValueText = value
	default:
		// Entries expose their line; menu values carry the shortcut. Both are
		// application text, not role/state identifiers to translate.
		snapshot.Text = value
	}
	return snapshot
}

func wineControlSpeech(event remote.AccessibleEvent, snapshot atspi.Snapshot, options presentation.Options) presentation.Speech {
	spoken := presentation.FocusSpeechWithOptions(snapshot, options)
	reading := config.DefaultSettings().Reading
	if options.Reading != nil {
		reading = *options.Reading
	}
	// These protocol states have no corresponding native Snapshot flag. Keep
	// their translated wording, except in displayed-text-only mode.
	if !reading.OnlySpeakDisplayedText {
		separator := " "
		if reading.EnablePauseBreaks {
			separator = ", "
		}
		nativeSelected := slices.Contains([]string{"icon", "list item", "tree item", "radio button", "radio menu item"}, snapshot.Role)
		for _, state := range strings.Split(event.States, ", ") {
			if state == "busy" || state == "pressed" && snapshot.ControlRole() != "toggle button" ||
				state == "selected" && !nativeSelected ||
				state == "password" && snapshot.Role != "password text" {
				spoken = spoken.Append(presentation.SpokenState(state), separator)
			}
		}
	}
	return spoken
}

func (presenter remoteSpeech) presentWineControl(event remote.AccessibleEvent, message string) bool {
	if event.EventType == "text" {
		return presenter.presentMessage(message, "wine-accessible-event")
	}
	settings := config.DefaultSettings()
	if presenter.live != nil {
		settings = presenter.live.Load()
	}
	options := presentationSettingsFromConfig(settings, presenter.controlOutput != nil)
	options.SoundCueAvailable = presenter.soundAvailable
	snapshot := wineControlSnapshot(event)
	spoken := wineControlSpeech(event, snapshot, options)
	fallbackOptions := options
	fallbackOptions.RoleSoundPresentation = "sound_and_speech"
	fallback := wineControlSpeech(event, snapshot, fallbackOptions)
	soundEvent := atspi.Event{Source: snapshot}
	if event.EventType == "state" {
		soundEvent.Type = "object:state-changed:checked"
	}
	request := speechRequest{
		Text: spoken.Text, Chunks: spoken.Chunks, FallbackText: fallback.Text, FallbackChunks: fallback.Chunks,
		Role: snapshot.ControlRole(), Sound: presentation.EventSoundCues(soundEvent, options),
		Cause: "wine-accessible-event", Append: true,
	}
	output := presenter.controlOutput
	if output == nil {
		output = presenter.speech
	}
	accepted := false
	if output != nil && (request.Text != "" || len(request.Sound) != 0) {
		output.Enqueue(request)
		accepted = true
	}
	// Sound-only speech must not remove role/state information from Braille.
	if presenter.braille != nil && fallback.Text != "" && presenter.braille.EnqueueMessage(fallback.Text) {
		accepted = true
	}
	return accepted
}
