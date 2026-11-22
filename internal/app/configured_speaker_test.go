// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/config"
)

func TestHardwareVoiceDefaultsUseNewScale(t *testing.T) {
	settings := config.DefaultSettings()
	settings.DefaultVoice = config.Voice{}
	voice := hardwareVoiceFor(settings, false, "default")
	for _, check := range []struct {
		name string
		got  *float64
		want float64
	}{
		{"rate", voice.Rate, 1},
		{"pitch", voice.Pitch, 11},
		{"volume", voice.Volume, 11},
	} {
		if check.got == nil || *check.got != check.want {
			t.Fatalf("unset hardware %s = %v, want %g", check.name, check.got, check.want)
		}
	}
	rate, pitch, gain := -20.0, 30.0, 40.0
	settings.DefaultVoice = config.Voice{Rate: &rate, AveragePitch: &pitch, Gain: &gain}
	voice = hardwareVoiceFor(settings, false, "default")
	if *voice.Rate != rate || *voice.Pitch != pitch || *voice.Volume != gain {
		t.Fatalf("explicit hardware voice changed: %+v", voice)
	}
}

type failingFirstSpeechUpdater struct {
	calls    []config.Settings
	stranded bool
}

func (updater *failingFirstSpeechUpdater) speechStranded() bool { return updater.stranded }

func (updater *failingFirstSpeechUpdater) UpdateConfiguration(_ context.Context, settings config.Settings) error {
	updater.calls = append(updater.calls, settings)
	if len(updater.calls) == 1 {
		// The candidate and reopenHardware's own restore both failed,
		// leaving no active voice.
		updater.stranded = true
		return errors.New("hardware candidate and restore failed")
	}
	updater.stranded = false
	return nil
}

func TestApplyRuntimeRestoresSpeechAfterFailedSwap(t *testing.T) {
	current := config.DefaultSettings()
	currentRate := 10.0
	current.DefaultVoice.Rate = &currentRate
	updater := &failingFirstSpeechUpdater{}
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), current, updater)
	next := current
	nextRate := 80.0
	next.DefaultVoice = config.Voice{Rate: &nextRate, AveragePitch: current.DefaultVoice.AveragePitch, Gain: current.DefaultVoice.Gain, Family: current.DefaultVoice.Family}
	if err := worker.applyRuntime(context.Background(), next, speechChangeExplicit); err == nil {
		t.Fatal("failed speech swap was accepted")
	}
	if len(updater.calls) != 2 {
		t.Fatalf("speech updates = %d, want candidate plus restore attempt", len(updater.calls))
	}
	restored := updater.calls[1]
	if restored.DefaultVoice.Rate == nil || *restored.DefaultVoice.Rate != currentRate {
		t.Fatalf("restore used %+v, want previous rate %g", restored.DefaultVoice, currentRate)
	}
}
