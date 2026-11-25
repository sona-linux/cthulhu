// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"fmt"
	"math"

	"git.stormux.org/storm/screenreader-common/hardware"
)

// Voice rate, average pitch and gain use Speech Dispatcher's -100..100 scale
// from schema 3. Earlier schemas, Orca/Python settings and the Orca-compatible
// D-Bus API use rate 0..100 and pitch/gain 0..10.
const (
	VoiceRate = iota
	VoicePitch
	VoiceGain
)

// These are the formulas Cthulhu used to send legacy values to Speech
// Dispatcher, so migrated voices keep sounding the same.
var legacyVoiceScales = [3]struct{ scale, offset, maximum float64 }{{2, 98, 100}, {20, 90, 10}, {15, 35, 10}}

func SpeechFromLegacy(field int, value float64) float64 {
	scale := legacyVoiceScales[field]
	return max(-100, min(100, math.Round(value*scale.scale-scale.offset)))
}

func LegacyFromSpeech(field int, value float64) float64 {
	scale := legacyVoiceScales[field]
	return max(0, min(scale.maximum, math.Round((value+scale.offset)/scale.scale*10)/10))
}

func voiceFields(voice *Voice) [3]**float64 {
	return [3]**float64{&voice.Rate, &voice.AveragePitch, &voice.Gain}
}

// voiceFromLegacy converts a legacy 0..100 / 0..10 voice to the -100..100
// scale. Finite values outside the legacy scale are rejected rather than
// clamped, so a corrupt schema-2 or Python settings file fails to load
// instead of silently changing the voice. Non-finite values stay invalid
// so validation still rejects them. SpeechFromLegacy retains clamping for
// the remote API, which must tolerate out-of-range requests.
func voiceFromLegacy(voice Voice) (Voice, error) {
	voice = cloneVoice(voice)
	for field, value := range voiceFields(&voice) {
		if *value != nil && !math.IsNaN(**value) && !math.IsInf(**value, 0) {
			maximum := legacyVoiceScales[field].maximum
			if **value < 0 || **value > maximum {
				return Voice{}, fmt.Errorf("legacy voice %s %g is outside 0 through %g", []string{"rate", "average-pitch", "gain"}[field], **value, maximum)
			}
			converted := SpeechFromLegacy(field, **value)
			*value = &converted
		}
	}
	return voice, nil
}

// Serial synthesizers used a different legacy conversion from SSIP, with
// rate 0..99 and pitch/gain 0..9. The same rejection rule applies.
func hardwareVoiceFromLegacy(voice Voice) (Voice, error) {
	voice = cloneVoice(voice)
	for field, value := range voiceFields(&voice) {
		if *value != nil && !math.IsNaN(**value) && !math.IsInf(**value, 0) {
			maximum := 9.0
			if field == VoiceRate {
				maximum = 99
			}
			if **value < 0 || **value > maximum {
				return Voice{}, fmt.Errorf("legacy hardware voice %s %g is outside 0 through %g", []string{"rate", "average-pitch", "gain"}[field], **value, maximum)
			}
			converted := math.Round(hardware.LegacyValue(**value, maximum))
			*value = &converted
		}
	}
	return voice, nil
}

// RoundSpeechValues keeps speech controls and persisted voices at whole
// steps without changing the caller's values or turning inheritance into values.
func RoundSpeechValues(settings Settings) Settings {
	for _, voice := range []*Voice{&settings.DefaultVoice, &settings.UppercaseVoice, &settings.HyperlinkVoice, &settings.SystemVoice, &settings.EchoVoice} {
		for _, field := range voiceFields(voice) {
			if *field != nil {
				value := math.Round(**field)
				*field = &value
			}
		}
	}
	return settings
}

// EffectiveVoice resolves a sparse voice over Default. Uppercase retains the
// established automatic pitch unless overridden or capital pitch is disabled.
func EffectiveVoice(settings Settings, kind string) Voice {
	voice := cloneVoice(settings.DefaultVoice)
	var override Voice
	switch kind {
	case "uppercase":
		pitch := 50.0
		if voice.AveragePitch != nil {
			// Never lower than the normal voice, which may sit at the maximum.
			pitch = min(100, max(pitch, *voice.AveragePitch+40))
		}
		if settings.RaisePitchForCapitals {
			voice.AveragePitch = &pitch
		}
		override = settings.UppercaseVoice
		if !settings.RaisePitchForCapitals {
			override.AveragePitch = nil
		}
	case "hyperlink":
		override = settings.HyperlinkVoice
	case "system":
		override = settings.SystemVoice
	}
	mergeVoice(&voice, cloneVoice(override))
	return voice
}
