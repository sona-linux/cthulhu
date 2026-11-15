// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"errors"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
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
	for _, name := range []string{"Reading", "Presentation", "Reading"} {
		worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
		if got := worker.settings.VoiceProfiles.Matching(config.Primary_voice(worker.settings)); got != name {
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
