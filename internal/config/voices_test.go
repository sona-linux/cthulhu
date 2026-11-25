// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSpeechNumbersPersistAsWholeSteps(t *testing.T) {
	settings := DefaultSettings()
	rate, pitch, gain := 61.29999999999999, 4.499999999999998, 4.999999999999999
	settings.DefaultVoice = Voice{Rate: &rate, AveragePitch: &pitch, Gain: &gain}
	settings.UppercaseVoice.AveragePitch = &pitch
	settings.HyperlinkVoice.Rate = &rate
	settings.SystemVoice.Gain = &gain
	settings.EchoVoice = settings.DefaultVoice
	path := filepath.Join(t.TempDir(), "settings.toml")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	for index, voice := range []Voice{loaded.DefaultVoice, loaded.UppercaseVoice, loaded.HyperlinkVoice, loaded.SystemVoice, loaded.EchoVoice} {
		for field, value := range []*float64{voice.Rate, voice.AveragePitch, voice.Gain} {
			if value != nil && *value != []float64{61, 4, 5}[field] {
				t.Fatalf("voice %d field %d = %g", index, field, *value)
			}
		}
	}
	if loaded.UppercaseVoice.Rate != nil || loaded.HyperlinkVoice.Gain != nil || loaded.SystemVoice.AveragePitch != nil {
		t.Fatal("rounding turned inheritance into explicit settings")
	}
	if *settings.DefaultVoice.AveragePitch != 4.499999999999998 {
		t.Fatal("saving mutated caller's voice")
	}
	contents, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(contents), "999999") || !strings.Contains(string(contents), "average-pitch = 4.0") {
		t.Fatalf("TOML does not contain rounded whole values: %v", err)
	}
	if err := store.SaveForApplication("Example Editor", settings); err != nil {
		t.Fatal(err)
	}
	contents, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	document, _, err := decodeDocument(contents)
	if err != nil {
		t.Fatal(err)
	}
	profile := document.Profiles[document.Applications["Example Editor"]]
	if profile.Speech.DefaultVoice != nil || profile.KeyEcho.EchoVoice != nil {
		t.Fatal("floating-point noise created application voice overrides")
	}
	appGain := 3.299999999999999
	settings.DefaultVoice.Gain = &appGain
	if err := store.SaveForApplication("Example Editor", settings); err != nil {
		t.Fatal(err)
	}
	application, found, err := store.LoadForApplication("Example Editor")
	if err != nil || !found || *application.DefaultVoice.Gain != 3 {
		t.Fatalf("application speech was not rounded: %+v, %v", application.DefaultVoice, err)
	}
}

func TestVoiceTypesPersistAndInheritAcrossApplications(t *testing.T) {
	settings := DefaultSettings()
	rate, pitch, gain := 62.0, 30.0, 4.0
	settings.DefaultVoice = Voice{Rate: &rate, AveragePitch: &pitch, Gain: &gain, Family: &VoiceFamily{Name: "Default person", Lang: "en"}}
	upper, link, system := 85.0, 30.0, 20.0
	settings.UppercaseVoice.AveragePitch = &upper
	settings.HyperlinkVoice.Rate = &link
	settings.SystemVoice.Gain = &system
	settings.Reading.IndentationPresentationMode = "both"
	store, err := NewStore(filepath.Join(t.TempDir(), "settings.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"uppercase", "hyperlink", "system"} {
		if !reflect.DeepEqual(EffectiveVoice(loaded, kind), EffectiveVoice(settings, kind)) {
			t.Fatalf("%s did not persist", kind)
		}
	}
	if loaded.Reading.IndentationPresentationMode != "both" {
		t.Fatal("indentation mode lost")
	}
	appSettings := loaded
	appPitch := 50.0
	appSettings.UppercaseVoice.AveragePitch = &appPitch
	if err := store.SaveForApplication("example-app", appSettings); err != nil {
		t.Fatal(err)
	}
	application, found, err := store.LoadForApplication("example-app")
	if err != nil || !found || *EffectiveVoice(application, "uppercase").AveragePitch != 50 {
		t.Fatalf("application voice = %+v, %v", application.UppercaseVoice, err)
	}
	global, err := store.Load()
	if err != nil || *EffectiveVoice(global, "uppercase").AveragePitch != 85 {
		t.Fatal("application voice changed global voice")
	}
	*store.Current().UppercaseVoice.AveragePitch = 0
	if *store.Current().UppercaseVoice.AveragePitch != 85 {
		t.Fatal("voice snapshots alias")
	}
	appSettings.UppercaseVoice = Voice{}
	if err := store.SaveForApplication("example-app", appSettings); err != nil {
		t.Fatal(err)
	}
	application, found, err = store.LoadForApplication("example-app")
	if err != nil || !found || application.UppercaseVoice.AveragePitch != nil || *EffectiveVoice(application, "uppercase").AveragePitch != 70 {
		t.Fatalf("application automatic pitch reset = %+v, %v", application.UppercaseVoice, err)
	}
}

func TestAutomaticUppercasePitchAndExplicitOverride(t *testing.T) {
	settings := DefaultSettings()
	for _, tc := range []struct{ normal, upper float64 }{{-100, 50}, {0, 50}, {10, 50}, {20, 60}, {50, 90}, {90, 100}, {100, 100}} {
		settings.DefaultVoice.AveragePitch = &tc.normal
		if got := *EffectiveVoice(settings, "uppercase").AveragePitch; got != tc.upper {
			t.Fatalf("normal %g: uppercase %g, want %g", tc.normal, got, tc.upper)
		}
	}
	chosen := 60.0
	settings.UppercaseVoice.AveragePitch = &chosen
	if *EffectiveVoice(settings, "uppercase").AveragePitch != chosen {
		t.Fatal("explicit uppercase pitch ignored")
	}
	settings.Reading.IndentationPresentationMode = "invalid"
	if Validate(settings) == nil {
		t.Fatal("invalid indentation mode accepted")
	}
}

func TestSchemaTwoVoicesMigrateToSpeechDispatcherScale(t *testing.T) {
	contents := `schema-version = 2
active-profile = "default"
[applications]
"Example Editor" = "editor"
[profiles.default.speech.default-voice]
rate = 50.0
average-pitch = 5.0
gain = 9.0
[profiles.default.speech.uppercase-voice]
average-pitch = 7.0
[profiles.default.key-echo.voice]
rate = 100.0
gain = 10.0
[profiles.editor.speech.default-voice]
rate = 0.0
`
	path := filepath.Join(t.TempDir(), "settings.toml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		name string
		got  *float64
		want float64
	}{
		{"default rate", settings.DefaultVoice.Rate, 2},
		{"default pitch", settings.DefaultVoice.AveragePitch, 10},
		{"default gain", settings.DefaultVoice.Gain, 100},
		{"uppercase pitch", settings.UppercaseVoice.AveragePitch, 50},
		{"echo rate", settings.EchoVoice.Rate, 100},
		{"echo gain", settings.EchoVoice.Gain, 100},
	} {
		if check.got == nil || *check.got != check.want {
			t.Fatalf("%s = %v, want %g", check.name, check.got, check.want)
		}
	}
	application, found, err := store.LoadForApplication("Example Editor")
	if err != nil || !found || *application.DefaultVoice.Rate != -98 {
		t.Fatalf("application profile was not migrated: %+v, %v", application.DefaultVoice, err)
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(saved), "schema-version = 3") {
		t.Fatalf("migrated settings were not saved as schema 3: %v", err)
	}
	reloaded, err := store.Load()
	if err != nil || *reloaded.DefaultVoice.Rate != 2 {
		t.Fatalf("schema 3 values were migrated twice: %v, %v", reloaded.DefaultVoice.Rate, err)
	}
	// The editor profile is preserved on save and still holds its migrated value.
	application, _, err = store.LoadForApplication("Example Editor")
	if err != nil || *application.DefaultVoice.Rate != -98 {
		t.Fatalf("application profile after save: %+v, %v", application.DefaultVoice, err)
	}
}

func TestLegacyFormulasRoundTripForRemoteAPI(t *testing.T) {
	for field, legacy := range []float64{50, 5, 9} {
		if got := LegacyFromSpeech(field, SpeechFromLegacy(field, legacy)); got != legacy {
			t.Fatalf("field %d: %g round-tripped to %g", field, legacy, got)
		}
	}
	if SpeechFromLegacy(VoiceRate, 1000) != 100 || LegacyFromSpeech(VoiceGain, -100) != 0 {
		t.Fatal("conversions were not clamped")
	}
}

func TestLegacyHardwareVoicesKeepTheirScale(t *testing.T) {
	contents := `schema-version = 2
active-profile = "default"
[applications]
"Example Editor" = "editor"
[profiles.default.speech]
server-factory = "hardwarefactory"
output-module = "doubletalk"
hardware-device = "/dev/fixture-synth"
[profiles.default.speech.default-voice]
rate = 0
average-pitch = 0
gain = 0
[profiles.default.key-echo.voice]
rate = 50
[profiles.editor.speech.default-voice]
average-pitch = 4.5
`
	path := writeConfig(t, contents)
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []*float64{settings.DefaultVoice.Rate, settings.DefaultVoice.AveragePitch, settings.DefaultVoice.Gain} {
		if value == nil || *value != -100 {
			t.Fatal("hardware minimum changed", value)
		}
	}
	if *settings.EchoVoice.Rate != 2 {
		t.Fatal("echo did not retain SSIP scale")
	}
	application, found, err := store.LoadForApplication("Example Editor")
	if err != nil || !found || *application.DefaultVoice.AveragePitch != 0 {
		t.Fatal(application.DefaultVoice, err)
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	reloaded, err := store.Load()
	if err != nil || *reloaded.DefaultVoice.Gain != -100 {
		t.Fatal(reloaded.DefaultVoice, err)
	}
}

func TestSchemaTwoOutOfRangeVoicesRejected(t *testing.T) {
	for name, voice := range map[string]string{
		"rate above legacy scale": "rate = 150.0",
		"gain below legacy scale": "gain = -3.0",
	} {
		t.Run(name, func(t *testing.T) {
			contents := "schema-version = 2\nactive-profile = \"default\"\n[profiles.default.speech.default-voice]\n" + voice + "\n"
			path := writeConfig(t, contents)
			store, err := NewStore(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.Load(); err == nil {
				t.Fatal("out-of-range legacy voice was clamped and accepted")
			}
			saved, err := os.ReadFile(path)
			if err != nil || string(saved) != contents {
				t.Fatalf("rejected load rewrote the settings file: %v", err)
			}
		})
	}
	// Hardware voices use the narrower 0..99 / 0..9 legacy scale.
	contents := "schema-version = 2\nactive-profile = \"default\"\n[profiles.default.speech]\nserver-factory = \"hardwarefactory\"\noutput-module = \"doubletalk\"\nhardware-device = \"/dev/fixture-synth\"\n[profiles.default.speech.default-voice]\nrate = 100.0\n"
	if _, err := Load(writeConfig(t, contents)); err == nil {
		t.Fatal("hardware rate 100 accepted on the 0..99 legacy scale")
	}
}

func TestLegacyPythonOutOfRangeVoiceRejected(t *testing.T) {
	path := writeConfig(t, "[general.voices.default]\nrate = 150.0\n")
	if _, err := Load(path); err == nil {
		t.Fatal("out-of-range Python legacy voice was clamped and accepted")
	}
}
