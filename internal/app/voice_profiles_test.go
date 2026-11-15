// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"errors"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/preferences"
	"git.stormux.org/storm/cthulhu/internal/speech"
	"git.stormux.org/storm/screenreader-common/voiceprofiles"
	"log/slog"
	"path/filepath"
	"reflect"
	"testing"
)

func TestQuickVoiceProfilesFailurePersistenceAndApplicationInheritance(t *testing.T) {
	settings := config.DefaultSettings()
	settings.Path = filepath.Join(t.TempDir(), "settings.toml")
	settings.VoiceProfiles.Profiles = []voiceprofiles.Profile{{Name: "Reading", Driver: "speech-dispatcher", Rate: 30, Pitch: 5, Volume: 80}, {Name: "Presentation", Driver: "speech-dispatcher", Rate: -10, Pitch: 0, Volume: 100}}
	var failure error
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, settingsUpdateFunc(func(context.Context, speech.Settings) error { return failure }))
	selectQuickSetting(t, worker, "speech.profile")
	failure = errors.New("fixture unavailable")
	worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
	if !reflect.DeepEqual(worker.settings.DefaultVoice, settings.DefaultVoice) {
		t.Fatal("failed profile changed current voice")
	}
	failure = nil
	saved := config.Primary_voice(settings)
	// After the last profile, Default restores the saved voice.
	for _, name := range []string{"Reading", "Presentation", "", "Reading"} {
		worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
		primary := config.Primary_voice(worker.settings)
		if got := worker.settings.VoiceProfiles.Matching(primary); got != name || name == "" && !voiceprofiles.Same_voice(primary, saved) {
			t.Fatal(got, name, worker.settings.DefaultVoice)
		}
	}
	worker.handleSpeechCommand(t.Context(), input.SaveSpeechSettings)
	loaded, err := config.Load(settings.Path)
	if err != nil || *loaded.DefaultVoice.Rate != 30 || len(loaded.VoiceProfiles.Profiles) != 2 {
		t.Fatal(loaded, err)
	}
	application := config.DefaultSettings()
	application = worker.quickSpeech.apply(application)
	if *application.DefaultVoice.Rate != 30 || *application.DefaultVoice.Gain != 80 {
		t.Fatal("profile lost across applications")
	}
	if !reflect.DeepEqual(application.EchoVoice, settings.EchoVoice) || !reflect.DeepEqual(application.SystemVoice, settings.SystemVoice) {
		t.Fatal("profile changed auxiliary voices")
	}
}

func TestQuickVoiceProfileDefaultRestoresSavedVoiceFromCustom(t *testing.T) {
	settings := config.DefaultSettings()
	settings.Path = filepath.Join(t.TempDir(), "settings.toml")
	settings.VoiceProfiles.Profiles = []voiceprofiles.Profile{{Name: "Reading", Driver: "speech-dispatcher", Rate: 30, Volume: 80}}
	saved := config.Primary_voice(settings)
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, settingsUpdateFunc(func(context.Context, speech.Settings) error { return nil }))
	var messages []string
	worker.announce = func(text string) { messages = append(messages, text) }
	selectQuickSetting(t, worker, "speech.rate")
	worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
	selectQuickSetting(t, worker, "speech.profile")
	if got := messages[len(messages)-1]; got != "Voice profile Custom" {
		t.Fatal("session voice not reported as Custom", got)
	}
	worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
	if got := messages[len(messages)-1]; got != "Default" || !voiceprofiles.Same_voice(config.Primary_voice(worker.settings), saved) {
		t.Fatal("Default did not restore the saved voice", messages, worker.settings.DefaultVoice)
	}
}

func TestQuickVoiceProfileDefaultIsFocusedApplicationVoice(t *testing.T) {
	global := config.DefaultSettings()
	global.Path = filepath.Join(t.TempDir(), "settings.toml")
	store, err := config.NewStore(global.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(global); err != nil {
		t.Fatal(err)
	}
	application := global
	rate, volume := 82.0, 40.0
	application.DefaultVoice.Rate, application.DefaultVoice.Gain = &rate, &volume
	if err := store.SaveForApplication("Voiced Application", application); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveForApplication("Plain Application", global); err != nil {
		t.Fatal(err)
	}
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), global, settingsUpdateFunc(func(context.Context, speech.Settings) error { return nil }))
	var messages []string
	worker.announce = func(text string) { messages = append(messages, text) }
	worker.switchApplication(t.Context(), "Voiced Application")
	selectQuickSetting(t, worker, "speech.profile")
	if got := messages[len(messages)-1]; got != "Voice profile Default" {
		t.Fatal("application voice not reported as Default", got)
	}
	selectQuickSetting(t, worker, "speech.rate")
	worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
	selectQuickSetting(t, worker, "speech.profile")
	if got := messages[len(messages)-1]; got != "Voice profile Custom" {
		t.Fatal("changed application voice not reported as Custom", got)
	}
	worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
	if got := messages[len(messages)-1]; got != "Default" || *worker.settings.DefaultVoice.Rate != 82 || *worker.settings.DefaultVoice.Gain != 40 {
		t.Fatal("Default did not restore the application voice", messages, worker.settings.DefaultVoice)
	}
	// An application without its own voice follows the global saved voice.
	worker.switchApplication(t.Context(), "Plain Application")
	if saved := worker.saved_voice(); saved == nil || !voiceprofiles.Same_voice(*saved, config.Primary_voice(global)) {
		t.Fatal("inherited application voice was not the global voice", saved)
	}
}

func TestAppliedNewVoiceProfileIsImmediatelyAvailableAcrossApplications(t *testing.T) {
	settings := config.DefaultSettings()
	settings.Path = filepath.Join(t.TempDir(), "settings.toml")
	store, err := config.NewStore(settings.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveForApplication("Mapped Application", settings); err != nil {
		t.Fatal(err)
	}
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, settingsUpdateFunc(func(context.Context, speech.Settings) error { return nil }))
	worker.switchApplication(t.Context(), "Mapped Application")
	if !worker.beginEdit(t.Context(), "") {
		t.Fatal("global preferences did not open")
	}
	values := preferences.FromSettings(worker.editing)
	values.VoiceProfiles.Profiles = []voiceprofiles.Profile{{Name: "Reading", Driver: "speech-dispatcher", Rate: 30, Volume: 80}}
	if result := worker.apply(t.Context(), preferences.Request{Values: values, Save: true}); !result.Accepted {
		t.Fatal(result.Message)
	}
	loaded, err := store.Load()
	if err != nil || len(loaded.VoiceProfiles.Profiles) != 1 {
		t.Fatal("new profile was not saved", loaded.VoiceProfiles, err)
	}
	for _, application := range []string{"Mapped Application", "Other Application"} {
		worker.switchApplication(t.Context(), application)
		selectQuickSetting(t, worker, "speech.profile")
		worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
		if got := config.Primary_voice(worker.settings); got.Rate != 30 || got.Volume != 80 {
			t.Fatal("new profile unavailable without restart", application, got)
		}
		worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting) // Return to Default.
	}
}

func TestProfileVoicePreviewReachesBackendWithoutCommitting(t *testing.T) {
	settings := config.DefaultSettings()
	updater := &voiceConfigurationRecorder{}
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, updater)
	profile := voiceprofiles.Profile{Name: "Reading", Driver: "speech-dispatcher", Module: "fixture", Language: "es", Voice: "Reading voice", Rate: 30, Pitch: -10, Volume: 80}
	draft, err := config.Apply_primary_voice(settings, profile)
	if err != nil {
		t.Fatal(err)
	}
	if response := worker.preview(t.Context(), preferences.Request{Values: preferences.FromSettings(draft), Preview: true}); !response.Accepted {
		t.Fatal(response.Message)
	}
	if got := config.Primary_voice(updater.settings); !voiceprofiles.Same_voice(got, profile) {
		t.Fatal("profile preview did not reach the speech backend", got)
	}
	if !reflect.DeepEqual(worker.settings, settings) || len(worker.settings.VoiceProfiles.Profiles) != 0 {
		t.Fatal("profile preview committed reader settings")
	}
	if response := worker.restorePreview(t.Context()); !response.Accepted || !reflect.DeepEqual(updater.settings, settings) {
		t.Fatal("profile preview did not restore the working voice", response)
	}
}
