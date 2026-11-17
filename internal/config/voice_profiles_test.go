// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package config

import (
	"git.stormux.org/storm/screenreader-common/voiceprofiles"
	"path/filepath"
	"reflect"
	"testing"
)

func TestVoiceProfilesPersistencePrimaryScopeAndApplicationSave(t *testing.T) {
	settings := DefaultSettings()
	settings.Path = filepath.Join(t.TempDir(), "settings.toml")
	rate := float64(25)
	settings.EchoVoice = Voice{Rate: &rate, Family: &VoiceFamily{Name: "Echo", Lang: "en"}}
	settings.SystemVoice = Voice{Rate: &rate}
	settings.UseCustomEchoVoice = true
	p := voiceprofiles.Profile{Name: "Reading", Driver: "speech-dispatcher", Module: "fixture", Voice: "Reader", Language: "es", Rate: 30, Pitch: -5, Volume: 80}
	settings.VoiceProfiles.Profiles = []voiceprofiles.Profile{p}
	store, err := NewStore(settings.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Save(settings); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || !reflect.DeepEqual(loaded.VoiceProfiles, settings.VoiceProfiles) {
		t.Fatal(loaded.VoiceProfiles, err)
	}
	loaded, err = ApplyPrimaryVoice(loaded, p)
	if err != nil || loaded.DefaultVoice.Family.Name != "Reader" || *loaded.DefaultVoice.Rate != 30 {
		t.Fatal(loaded, err)
	}
	if !reflect.DeepEqual(loaded.EchoVoice, settings.EchoVoice) || !reflect.DeepEqual(loaded.SystemVoice, settings.SystemVoice) || loaded.UseCustomEchoVoice != settings.UseCustomEchoVoice {
		t.Fatal("profile changed echo/system voices")
	}
	loaded.VoiceProfiles.Profiles[0].Name = "Application must not change catalog"
	if err = store.SaveForApplication("fixture-application", loaded); err != nil {
		t.Fatal(err)
	}
	global, err := store.Load()
	if err != nil || global.VoiceProfiles.Profiles[0].Name != "Reading" {
		t.Fatal(global.VoiceProfiles, err)
	}
	current := store.Current()
	current.VoiceProfiles.Profiles[0].Name = "Mutated"
	if store.Current().VoiceProfiles.Profiles[0].Name != "Reading" {
		t.Fatal("profile list aliased store")
	}
	global.VoiceProfiles = global.VoiceProfiles.Remove(0)
	if err = store.Save(global); err != nil {
		t.Fatal(err)
	}
	global, err = store.Load()
	if err != nil || len(global.VoiceProfiles.Profiles) != 0 {
		t.Fatal(global.VoiceProfiles, err)
	}
}

func TestDECtalkUSBProfileNeedsNoSerialDevice(t *testing.T) {
	settings := DefaultSettings()
	settings.UseCustomEchoSpeechServer = false
	p := voiceprofiles.Profile{Name: "Desk", Driver: "dectalk-usb", Rate: 10}
	next, err := ApplyPrimaryVoice(settings, p)
	if err != nil {
		t.Fatal(err)
	}
	if next.SpeechServerFactory != "hardwarefactory" || next.SpeechOutputModule != "dectalk-usb" {
		t.Fatal(next.SpeechServerFactory, next.SpeechOutputModule)
	}
	if got := PrimaryVoice(next); got.Driver != "dectalk-usb" {
		t.Fatal("round trip", got)
	}
	serial := next
	serial.SpeechOutputModule = "dectalk"
	serial.HardwareSpeechDevice = ""
	if err := Validate(serial); err == nil {
		t.Fatal("serial DECtalk accepted without a device path")
	}
}
