// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"git.stormux.org/storm/screenreader-common/voiceprofiles"
	"math"
	"strings"
)

func PrimaryVoice(settings Settings) voiceprofiles.Profile {
	p := voiceprofiles.Profile{Driver: "speech-dispatcher", Module: settings.SpeechOutputModule, Volume: 100}
	number := func(v *float64, fallback int) int {
		if v != nil {
			return int(math.Round(*v))
		}
		return fallback
	}
	p.Rate = number(settings.DefaultVoice.Rate, 0)
	p.Pitch = number(settings.DefaultVoice.AveragePitch, 0)
	p.Volume = number(settings.DefaultVoice.Gain, 100)
	if f := settings.DefaultVoice.Family; f != nil {
		p.Voice = f.Name
		p.Language = strings.TrimSuffix(f.Lang+"-"+f.Dialect, "-")
		p.Variant = f.Variant
	}
	if settings.SpeechServerFactory == "hardwarefactory" {
		p.Driver = settings.SpeechOutputModule
		p.Module = ""
		p.Voice = ""
		p.Language = ""
		p.Variant = ""
		p.Device = settings.HardwareSpeechDevice
		p.BaudRate = settings.HardwareSpeechBaudRate
	}
	return p
}

func ApplyPrimaryVoice(settings Settings, p voiceprofiles.Profile) (Settings, error) {
	if err := p.Normalize().Validate(); err != nil {
		return settings, err
	}
	next := settings
	next.SpeechServerFactory = "speechdispatcherfactory"
	next.SpeechOutputModule = p.Module
	voice := Voice{}
	rate, pitch, volume := float64(p.Rate), float64(p.Pitch), float64(p.Volume)
	voice.Rate = &rate
	voice.AveragePitch = &pitch
	voice.Gain = &volume
	if p.Driver != "speech-dispatcher" {
		next.SpeechServerFactory = "hardwarefactory"
		next.SpeechOutputModule = p.Driver
		// DECtalk USB has no device path or baud rate; keep the saved serial
		// settings for when a serial synthesizer is chosen again.
		if p.Driver != "dectalk-usb" {
			next.HardwareSpeechDevice = p.Device
			next.HardwareSpeechBaudRate = p.BaudRate
		}
	} else if p.Voice != "" || p.Language != "" {
		voice.Family = &VoiceFamily{Name: p.Voice, Lang: p.Language, Variant: p.Variant}
	}
	next.DefaultVoice = voice
	if err := Validate(next); err != nil {
		return settings, err
	}
	return next, nil
}
