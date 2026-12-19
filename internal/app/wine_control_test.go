// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"slices"
	"strings"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/remote"
)

func TestWineControlNativeSoundsAndRoles(t *testing.T) {
	for _, tc := range []struct {
		role, states, wantRole string
		cues                   []string
	}{
		{"push button", "", "push button", []string{"button"}},
		{"menu item", "", "menu item", nil},
		{"menu item", "checked", "check menu item", []string{"checkbox_checked"}},
		{"check box", "not checked", "check box", []string{"checkbox_unchecked"}},
		{"check box", "half checked, unavailable", "check box", []string{"checkbox_mixed"}},
		{"radio button", "checked", "radio button", []string{"radiobutton_checked"}},
		{"combo box", "", "combo box", []string{"combobox"}},
		{"custom gauge", "busy", "custom gauge", nil},
	} {
		t.Run(tc.role+tc.states, func(t *testing.T) {
			settings := config.DefaultSettings()
			settings.EnableSound, settings.PlaySoundForRole, settings.PlaySoundForState = true, true, true
			settings.PlaySoundForPositionInSet = false
			settings.RoleSoundPresentation = "sound_and_speech"
			live := &liveSettings{}
			live.Store(settings)
			output := &remoteSpeechQueue{}
			handler := remoteSpeech{controlOutput: output, live: live, soundAvailable: func(string) bool { return true }}
			if !handler.presentWineControl(remote.AccessibleEvent{EventType: "focus", Name: "Option", Role: tc.role, States: tc.states}, "ignored") {
				t.Fatal("control rejected")
			}
			request := output.requests[0]
			var cues []string
			for _, cue := range request.Sound {
				cues = append(cues, cue.Name)
			}
			if request.Role != tc.wantRole || !slices.Equal(cues, tc.cues) || !request.Append || request.Cause != "wine-accessible-event" {
				t.Fatalf("lost native role or sound policy: %+v", request)
			}
			if tc.states == "busy" && !strings.Contains(request.Text, "busy") {
				t.Fatalf("lost custom control state: %+v", request)
			}
		})
	}
}

func TestWineControlSoundOnlyKeepsBrailleAndFallback(t *testing.T) {
	settings := config.DefaultSettings()
	settings.EnableSound, settings.PlaySoundForRole, settings.PlaySoundForState = true, true, true
	settings.RoleSoundPresentation = "sound_only"
	live := &liveSettings{}
	live.Store(settings)
	output := &remoteSpeechQueue{}
	braille := &remoteBrailleQueue{running: true}
	handler := remoteSpeech{controlOutput: output, braille: braille, live: live, soundAvailable: func(string) bool { return true }}
	event := remote.AccessibleEvent{EventType: "focus", Name: "Option", Role: "check box", States: "checked, unavailable"}
	handler.presentWineControl(event, "ignored")
	request := output.requests[0]
	if strings.Contains(request.Text, "checked") || strings.Contains(request.Text, "check box") || !strings.Contains(request.Text, "grayed") {
		t.Fatalf("sound-only semantics: %+v", request)
	}
	if !strings.Contains(request.FallbackText, "checked") || !strings.Contains(request.FallbackText, "check box") || braille.text[0] != request.FallbackText {
		t.Fatalf("fallback or Braille lost semantics: %+v, %v", request, braille.text)
	}
	// If audio rejects the cue, outputQueue must restore the spoken semantics.
	speech := &remoteSpeechQueue{}
	queue := outputQueue{speech: speech, sounds: rejectingSound{}}
	queue.Enqueue(request)
	if speech.requests[0].Text != request.FallbackText {
		t.Fatal("failed audio did not restore speech")
	}
	handler.soundAvailable = func(string) bool { return false }
	handler.presentWineControl(event, "ignored")
	if len(output.requests[1].Sound) != 0 || !strings.Contains(output.requests[1].Text, "checked") {
		t.Fatal("missing theme cue suppressed its spoken state")
	}
}

func TestWineControlUsesReadingAndSoundPreferences(t *testing.T) {
	settings := config.DefaultSettings()
	settings.EnableSound, settings.PlaySoundForPositionInSet = true, true
	settings.RoleSoundPresentation = "sound_and_speech"
	settings.Reading.EnablePositionSpeaking = false
	settings.Reading.SpeakRoleBeforeContent = true
	settings.SpeakDescription = false
	live := &liveSettings{}
	live.Store(settings)
	output := &remoteSpeechQueue{}
	handler := remoteSpeech{controlOutput: output, live: live, soundAvailable: func(string) bool { return true }}
	event := remote.AccessibleEvent{EventType: "focus", Name: "Open", Role: "menu item", Value: "Ctrl+O", Description: "Help", Position: 2, Count: 4}
	handler.presentWineControl(event, "ignored")
	request := output.requests[0]
	if !strings.HasPrefix(request.Text, "menu item") || strings.Contains(request.Text, "Help") || strings.Contains(request.Text, "2 of 4") || len(request.Sound) != 1 {
		t.Fatalf("reading or position-sound preferences ignored: %+v", request)
	}
	settings.RoleSoundPresentation = "speech_only"
	settings.Reading.EnablePositionSpeaking = true
	live.Store(settings)
	handler.presentWineControl(event, "ignored")
	if len(output.requests[1].Sound) != 0 || !strings.Contains(output.requests[1].Text, "2 of 4") {
		t.Fatal("speech-only or spoken position preference ignored")
	}
	settings.Reading.OnlySpeakDisplayedText = true
	live.Store(settings)
	handler.presentWineControl(event, "ignored")
	if output.requests[2].Text != "Open Ctrl+O" {
		t.Fatalf("displayed-text-only ignored: %+v", output.requests[2])
	}
}

func TestWineControlCoalescingRetainsSemantics(t *testing.T) {
	settings := config.DefaultSettings()
	settings.EnableSound, settings.PlaySoundForState = true, true
	settings.RoleSoundPresentation = "sound_and_speech"
	live := &liveSettings{}
	live.Store(settings)
	output := &remoteSpeechQueue{}
	handler := remoteSpeech{controlOutput: output, live: live, soundAvailable: func(string) bool { return true }}
	owner := newWineEventPresenter(handler.presentWineControl)
	defer owner.Close()
	event := remote.AccessibleEvent{SourceID: "option", EventType: "focus", Name: "Option", Role: "check box", States: "not checked"}
	owner.Present(event)
	event.EventType, event.States = "state", "checked"
	owner.Present(event)
	owner.flush()
	if len(output.requests) != 1 || !strings.Contains(output.requests[0].Text, "checked") || output.requests[0].Sound[0].Name != "checkbox_checked" {
		t.Fatalf("coalesced focus lost updated state: %+v", output.requests)
	}
	if owner.Present(event) {
		t.Fatal("unchanged state repeated")
	}
}

func TestWineControlProtectsValuesAndKeepsEditorSeparate(t *testing.T) {
	output := &remoteSpeechQueue{}
	braille := &remoteBrailleQueue{running: true}
	handler := remoteSpeech{speech: output, controlOutput: output, braille: braille}
	handler.presentWineControl(remote.AccessibleEvent{EventType: "focus", Name: "PIN", Role: "edit", Value: "secret", Description: "password"}, "secret")
	if strings.Contains(output.requests[0].Text, "secret") || strings.Contains(braille.text[0], "secret") || output.requests[0].Role != "password text" {
		t.Fatal("protected value leaked")
	}
	handler.presentWineControl(remote.AccessibleEvent{EventType: "text", Role: "entry"}, "line")
	if output.requests[1].Text != "line" || len(output.requests[1].Sound) != 0 {
		t.Fatal("editor action gained control cues")
	}
}

func TestWineControlStatesAreNotRepeated(t *testing.T) {
	for _, event := range []remote.AccessibleEvent{
		{EventType: "focus", Role: "radio button", States: "checked, selected"},
		{EventType: "focus", Role: "radio menu item", States: "selected"},
		{EventType: "focus", Role: "icon", States: "selected"},
	} {
		output := &remoteSpeechQueue{}
		handler := remoteSpeech{speech: output}
		handler.presentWineControl(event, "ignored")
		if len(output.requests) != 1 || strings.Count(output.requests[0].Text, "selected") != 1 || strings.Contains(output.requests[0].Text, "not selected") {
			t.Fatalf("selected state lost or repeated: %+v", output.requests)
		}
	}
}
