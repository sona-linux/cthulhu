// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/preferences"
	"git.stormux.org/storm/cthulhu/internal/speech"
	"git.stormux.org/storm/screenreader-common/quicksettings"
)

// selectQuickSetting moves the quick menu to id with ordinary commands.
func selectQuickSetting(t *testing.T, worker *preferencesWorker, id string) {
	t.Helper()
	for range 4 {
		for range 32 {
			worker.handleSpeechCommand(t.Context(), input.SelectNextSpeechSetting)
			if entry, ok := worker.quickMenu.Selected(); ok && entry.ID == id {
				return
			}
		}
		worker.handleSpeechCommand(t.Context(), input.SelectNextSpeechCategory)
		if entry, ok := worker.quickMenu.Selected(); ok && entry.ID == id {
			return
		}
	}
	t.Fatalf("quick setting %s not found", id)
}

func TestSpeechShortcutsApplySaveAndFailure(t *testing.T) {
	settings := config.DefaultSettings()
	settings.Path = filepath.Join(t.TempDir(), "settings.toml")
	rate := 50.0
	settings.DefaultVoice.Rate = &rate
	var applied speech.Settings
	var updateError error
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, settingsUpdateFunc(func(_ context.Context, next speech.Settings) error {
		if updateError != nil {
			return updateError
		}
		applied = next
		return nil
	}))
	worker.live = &liveSettings{}
	worker.live.Store(settings)
	message := ""
	worker.announce = func(text string) { message = text }
	command := func(c input.Command) { t.Helper(); worker.handleSpeechCommand(context.Background(), c) }
	selectQuickSetting(t, worker, "speech.rate")
	command(input.IncreaseSpeechSetting)
	if message != "60" || applied.Rate == nil || *applied.Rate != 60 || *worker.live.Load().DefaultVoice.Rate != 60 || rate != 50 {
		t.Fatalf("rate: message %q, applied %+v, original %g", message, applied, rate)
	}
	updateError = errors.New("backend unavailable")
	command(input.IncreaseSpeechSetting)
	if message != "Rate was not changed" || *worker.live.Load().DefaultVoice.Rate != 60 {
		t.Fatal("failed update changed session", message)
	}
	updateError = nil
	worker.catalog = speech.Catalog{"": {{Name: "default", Language: "en"}}, "alpha": {{Name: "one", Language: "en"}, {Name: "two", Language: "en"}}, "beta": {{Name: "three", Language: "en"}}}
	for _, want := range []string{"Pitch 0", "Volume 100", "Voice profile Custom", "Speech-dispatcher module default"} {
		command(input.SelectNextSpeechSetting)
		if message != want {
			t.Fatalf("got %q, want %q", message, want)
		}
	}
	command(input.IncreaseSpeechSetting)
	if message != "alpha" || applied.OutputModule != "alpha" || applied.SynthesisVoice != "one" {
		t.Fatalf("module: %q %+v", message, applied)
	}
	command(input.SelectNextSpeechSetting)
	if message != "Speech-dispatcher language en" {
		t.Fatal(message)
	}
	command(input.SelectNextSpeechSetting)
	if message != "Speech-dispatcher voice one" {
		t.Fatal(message)
	}
	command(input.IncreaseSpeechSetting)
	if applied.SynthesisVoice != "two" {
		t.Fatalf("voice: %+v", applied)
	}
	command(input.SelectNextSpeechSetting)
	if message != "Rate 60" {
		t.Fatal("selector did not move from voice to rate", message)
	}
	command(input.SaveSpeechSettings)
	if message != "Speech settings saved" {
		t.Fatal(message)
	}
	store, err := config.NewStore(settings.Path)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if saved.SpeechOutputModule != "alpha" || saved.DefaultVoice.Family.Name != "two" || *saved.DefaultVoice.Rate != 60 {
		t.Fatalf("saved settings did not retain speech choices: %+v", saved.DefaultVoice)
	}
	worker.settings.Path = t.TempDir()
	worker.globalSettings.Path = worker.settings.Path
	command(input.SaveSpeechSettings)
	if message != "Speech settings could not be saved" {
		t.Fatal(message)
	}
	// A backend failure must not affect later selection or saving.
	command(input.SelectPreviousSpeechSetting)
	if message != "Speech-dispatcher voice two" {
		t.Fatal("selector did not recover", message)
	}
}

func TestQuickSettingsCategoriesReadingAndKeyboard(t *testing.T) {
	settings := config.DefaultSettings()
	settings.VerbalizePunctuationStyle = 2
	settings.Reading.EnableIndentation = false
	settings.Reading.SpeakBlankLines = false
	settings.EnableEchoByWord = false
	var applied []speech.Settings
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, settingsUpdateFunc(func(_ context.Context, next speech.Settings) error {
		applied = append(applied, next)
		return nil
	}))
	// Category navigation must not query the build machine's speech service.
	worker.catalog = speech.Catalog{"": {{Name: "default", Language: "en"}}}
	worker.live = &liveSettings{}
	worker.live.Store(settings)
	var messages []string
	worker.announce = func(text string) { messages = append(messages, text) }
	steps := []struct {
		command input.Command
		want    string
	}{
		{input.SelectNextSpeechCategory, "Reading. Punctuation level some"},
		{input.IncreaseSpeechSetting, "none"},
		{input.IncreaseSpeechSetting, "all"},
		{input.SelectNextSpeechSetting, "Indentation none"},
		{input.IncreaseSpeechSetting, "speech"},
		{input.IncreaseSpeechSetting, "beeps"},
		{input.SelectPreviousSpeechSetting, "Punctuation level all"},
		{input.SelectNextSpeechCategory, "Keyboard. Key echo checked"},
		{input.SelectNextSpeechSetting, "Character echo unchecked"},
		{input.SelectNextSpeechSetting, "Word echo unchecked"},
		{input.IncreaseSpeechSetting, "checked"},
		{input.SelectNextSpeechCategory, "Speech. Speech-dispatcher module default"},
		{input.SelectPreviousSpeechCategory, "Keyboard. Word echo checked"},
	}
	for _, step := range steps {
		worker.handleSpeechCommand(t.Context(), step.command)
		if got := messages[len(messages)-1]; got != step.want {
			t.Fatalf("got %q, want %q", got, step.want)
		}
	}
	live := worker.live.Load()
	if live.VerbalizePunctuationStyle != 0 || !live.Reading.EnableIndentation || live.Reading.IndentationPresentationMode != "beeps" || !live.EnableEchoByWord {
		t.Fatalf("quick changes were not published: %+v", live.Reading)
	}
	if worker.globalSettings.VerbalizePunctuationStyle != 0 || !worker.globalSettings.EnableEchoByWord {
		t.Fatal("quick changes did not reach the session's global settings")
	}
	// Punctuation reaches speech; indentation and key echo do not reconfigure it.
	if len(applied) != 2 || applied[len(applied)-1].Punctuation != "all" {
		t.Fatalf("speech updates = %+v", applied)
	}
	selectQuickSetting(t, worker, "reading.blank-lines")
	worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
	if !worker.live.Load().Reading.SpeakBlankLines || messages[len(messages)-1] != "checked" {
		t.Fatal("reading toggle", messages[len(messages)-1])
	}
}

func TestQuickSpeechFollowsWindowSwitchesAndSavesGlobally(t *testing.T) {
	for _, id := range []string{"speech.rate", "speech.pitch", "speech.volume", "speech.module", "speech.language", "speech.voice", "keyboard.word-echo"} {
		t.Run(id, func(t *testing.T) {
			global := config.DefaultSettings()
			global.Path = filepath.Join(t.TempDir(), "settings.toml")
			rate, pitch, gain := 50.0, 50.0, 50.0
			global.DefaultVoice = config.Voice{Rate: &rate, AveragePitch: &pitch, Gain: &gain,
				Family: &config.VoiceFamily{Name: "one", Lang: "en"}}
			global.SpeechOutputModule = "alpha"
			application := global
			appRate, appPitch, appGain := 25.0, 20.0, 20.0
			application.DefaultVoice = config.Voice{Rate: &appRate, AveragePitch: &appPitch, Gain: &appGain,
				Family: &config.VoiceFamily{Name: "three", Lang: "en"}}
			application.SpeechOutputModule = "beta"
			application.TimeFormat = "24-hour"
			store, err := config.NewStore(global.Path)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Save(global); err != nil {
				t.Fatal(err)
			}
			for _, app := range []string{"Cached Application", "New Application"} {
				if err := store.SaveForApplication(app, application); err != nil {
					t.Fatal(err)
				}
			}
			original, err := os.ReadFile(global.Path)
			if err != nil {
				t.Fatal(err)
			}
			var applied speech.Settings
			worker := newPreferencesWorker(slog.New(slog.DiscardHandler), global,
				settingsUpdateFunc(func(_ context.Context, next speech.Settings) error { applied = next; return nil }))
			worker.live = &liveSettings{}
			worker.live.Store(global)
			worker.catalog = speech.Catalog{"alpha": {{Name: "one", Language: "en"}, {Name: "two", Language: "en"}, {Name: "French", Language: "fr"}},
				"beta": {{Name: "three", Language: "en"}}}
			ctx := t.Context()
			worker.switchApplication(ctx, "Cached Application")
			worker.switchApplication(ctx, "Presentation")
			selectQuickSetting(t, worker, id)
			applied = speechSettingsFromConfig(worker.settings)
			worker.handleSpeechCommand(ctx, input.IncreaseSpeechSetting)
			adjusted := worker.settings
			change := func(base config.Settings) config.Settings {
				switch id {
				case "speech.rate":
					value := 60.0
					base.DefaultVoice.Rate = &value
				case "speech.pitch":
					value := 60.0
					base.DefaultVoice.AveragePitch = &value
				case "speech.volume":
					value := 60.0
					base.DefaultVoice.Gain = &value
				case "speech.module":
					base.SpeechOutputModule = "beta"
					base.DefaultVoice.Family = &config.VoiceFamily{Name: "three", Lang: "en"}
				case "speech.language":
					base.SpeechOutputModule = "alpha"
					base.DefaultVoice.Family = &config.VoiceFamily{Lang: "fr"}
				case "speech.voice":
					base.SpeechOutputModule = "alpha"
					base.DefaultVoice.Family = &config.VoiceFamily{Name: "two", Lang: "en"}
				case "keyboard.word-echo":
					base.EnableEchoByWord = !global.EnableEchoByWord
				}
				return base
			}
			check := func(base config.Settings) {
				t.Helper()
				base = change(base)
				if !reflect.DeepEqual(speechSettingsFromConfig(worker.settings), speechSettingsFromConfig(base)) ||
					!reflect.DeepEqual(speechSettingsFromConfig(worker.live.Load()), speechSettingsFromConfig(base)) ||
					!reflect.DeepEqual(applied, speechSettingsFromConfig(base)) {
					t.Fatalf("speech choice lost in %q: got %+v, want %+v", worker.activeApp, worker.settings.DefaultVoice, base.DefaultVoice)
				}
				if worker.settings.EnableEchoByWord != base.EnableEchoByWord || worker.live.Load().EnableEchoByWord != base.EnableEchoByWord {
					t.Fatalf("word echo lost in %q", worker.activeApp)
				}
				if worker.settings.TimeFormat != base.TimeFormat {
					t.Fatal("quick settings changed unrelated application preferences")
				}
			}
			check(global)
			for _, app := range []string{"Cached Application", "New Application", "Other Application", "Presentation"} {
				worker.switchApplication(ctx, app)
				base := global
				if app == "Cached Application" || app == "New Application" {
					base = application
				}
				check(base)
			}
			contents, err := os.ReadFile(global.Path)
			if err != nil || string(contents) != string(original) {
				t.Fatalf("unsaved shortcuts wrote settings: %v", err)
			}
			// Saving while an application profile is active must update the global
			// choice without copying its other preferences into the default.
			worker.switchApplication(ctx, "Cached Application")
			worker.handleSpeechCommand(ctx, input.SaveSpeechSettings)
			loaded, err := store.Load()
			if err != nil || !reflect.DeepEqual(speechSettingsFromConfig(loaded), speechSettingsFromConfig(adjusted)) || loaded.TimeFormat != global.TimeFormat || loaded.EnableEchoByWord != adjusted.EnableEchoByWord {
				t.Fatalf("global settings were not saved: %+v, %v", loaded, err)
			}
			appLoaded, mapped, err := store.LoadForApplication("Cached Application")
			if err != nil || !mapped || !reflect.DeepEqual(speechSettingsFromConfig(appLoaded), speechSettingsFromConfig(application)) {
				t.Fatalf("save shortcut overwrote application profile: %+v, %v", appLoaded, err)
			}
			if _, mapped, err := store.LoadForApplication("Presentation"); err != nil || mapped {
				t.Fatalf("quick settings created an application profile: %t, %v", mapped, err)
			}
			worker.switchApplication(ctx, "Presentation")
			check(global)
			worker.switchApplication(ctx, "Cached Application")
			check(application)
			restarted := newPreferencesWorker(slog.New(slog.DiscardHandler), loaded,
				settingsUpdateFunc(func(_ context.Context, next speech.Settings) error { applied = next; return nil }))
			restarted.switchApplication(ctx, "Presentation")
			if !reflect.DeepEqual(speechSettingsFromConfig(restarted.settings), speechSettingsFromConfig(adjusted)) {
				t.Fatal("saved global speech did not survive restart")
			}
		})
	}
}

func TestQuickSpeechFailureAndPreferencesReplacement(t *testing.T) {
	global := config.DefaultSettings()
	global.Path = filepath.Join(t.TempDir(), "settings.toml")
	rate := 50.0
	global.DefaultVoice.Rate = &rate
	var updateError error
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), global,
		settingsUpdateFunc(func(context.Context, speech.Settings) error { return updateError }))
	application := global
	appRate := 25.0
	application.DefaultVoice.Rate = &appRate
	worker.appSettings["Example Editor"] = application
	ctx := t.Context()
	worker.switchApplication(ctx, "Presentation")
	selectQuickSetting(t, worker, "speech.rate")
	worker.handleSpeechCommand(ctx, input.IncreaseSpeechSetting)
	worker.handleSpeechCommand(ctx, input.SelectNextSpeechSetting)
	worker.handleSpeechCommand(ctx, input.IncreaseSpeechSetting)
	message := ""
	worker.announce = func(text string) { message = text }
	updateError = errors.New("backend unavailable")
	worker.handleSpeechCommand(ctx, input.IncreaseSpeechSetting)
	updateError = nil
	path := worker.globalSettings.Path
	worker.globalSettings.Path = t.TempDir()
	worker.handleSpeechCommand(ctx, input.SaveSpeechSettings)
	if message != "Speech settings could not be saved" {
		t.Fatal(message)
	}
	worker.globalSettings.Path = path
	worker.switchApplication(ctx, "Example Editor")
	if *worker.settings.DefaultVoice.Rate != 60 || *worker.settings.DefaultVoice.AveragePitch != 10 {
		t.Fatal("failed adjustment or save lost prior session choices")
	}
	if !worker.beginEdit(ctx, "") {
		t.Fatal("could not open global preferences")
	}
	values := preferences.FromSettings(worker.editing)
	appliedRate := 70.0
	values.Rate = &appliedRate
	updateError = errors.New("backend unavailable")
	if response := worker.apply(ctx, preferences.Request{Values: values}); response.Accepted {
		t.Fatal("failed preferences apply was accepted")
	}
	if settings, err := worker.applicationSettings("Example Editor"); err != nil || *settings.DefaultVoice.Rate != 60 {
		t.Fatalf("failed preferences apply discarded quick speech: %v", err)
	}
	updateError = nil
	if response := worker.apply(ctx, preferences.Request{Values: values}); !response.Accepted {
		t.Fatal(response.Message)
	}
	if *worker.settings.DefaultVoice.Rate != 25 || *worker.globalSettings.DefaultVoice.Rate != 70 {
		t.Fatal("explicit preferences apply did not restore application profile ownership")
	}
	worker.editingActive = false
	worker.switchApplication(ctx, "Presentation")
	if *worker.settings.DefaultVoice.Rate != 70 {
		t.Fatal("old quick speech choice replaced applied preferences")
	}
}

func TestSpeechShortcutReadsAndSavesRoundedNumbers(t *testing.T) {
	settings := config.DefaultSettings()
	settings.Path = filepath.Join(t.TempDir(), "settings.toml")
	rate, pitch, gain := 89.99999999999999, 4.499999999999998, 4.999999999999999
	settings.DefaultVoice = config.Voice{Rate: &rate, AveragePitch: &pitch, Gain: &gain}
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, nil)
	message := ""
	worker.announce = func(text string) { message = text }
	selectQuickSetting(t, worker, "speech.rate")
	for _, step := range []struct {
		command input.Command
		want    string
	}{
		{input.SelectNextSpeechSetting, "Pitch 4"},
		{input.SelectNextSpeechSetting, "Volume 5"},
		{input.SelectPreviousSpeechSetting, "Pitch 4"},
		{input.SelectPreviousSpeechSetting, "Rate 90"},
	} {
		worker.handleSpeechCommand(t.Context(), step.command)
		if message != step.want {
			t.Fatalf("got %q, want %q", message, step.want)
		}
	}
	if _, err := os.Stat(settings.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("checking speech settings created a file: %v", err)
	}
	worker.handleSpeechCommand(t.Context(), input.SaveSpeechSettings)
	store, err := config.NewStore(settings.Path)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.Load()
	if err != nil || *saved.DefaultVoice.Rate != 90 || *saved.DefaultVoice.AveragePitch != 4 || *saved.DefaultVoice.Gain != 5 {
		t.Fatalf("speech numbers were not saved rounded: %+v, %v", saved.DefaultVoice, err)
	}
}

func TestSpeechShortcutNumericBounds(t *testing.T) {
	for index, id := range []string{"speech.rate", "speech.pitch", "speech.volume"} {
		settings := config.DefaultSettings()
		worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, settingsUpdateFunc(func(context.Context, speech.Settings) error { return nil }))
		selectQuickSetting(t, worker, id)
		fields := []**float64{&worker.settings.DefaultVoice.Rate, &worker.settings.DefaultVoice.AveragePitch, &worker.settings.DefaultVoice.Gain}
		maximum := 100.0
		*fields[index] = &maximum
		worker.handleSpeechCommand(context.Background(), input.IncreaseSpeechSetting)
		if **fields[index] != 100 {
			t.Fatal("upper bound exceeded")
		}
		minimum := -100.0
		*fields[index] = &minimum
		worker.handleSpeechCommand(context.Background(), input.DecreaseSpeechSetting)
		if **fields[index] != -100 {
			t.Fatal("lower bound exceeded")
		}
		worker.handleSpeechCommand(context.Background(), input.IncreaseSpeechSetting)
		if **fields[index] != -90 {
			t.Fatalf("step %g, want -90", **fields[index])
		}
	}
}

func TestSpeechShortcutUnavailableDiscovery(t *testing.T) {
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), config.DefaultSettings(), nil)
	worker.discover = func(context.Context, string) (speech.Catalog, error) { return nil, errors.New("offline") }
	message := ""
	worker.announce = func(text string) { message = text }
	selectQuickSetting(t, worker, "speech.module")
	worker.handleSpeechCommand(context.Background(), input.IncreaseSpeechSetting)
	if message != "Speech settings unavailable" || worker.settings.SpeechOutputModule != "" {
		t.Fatal(message)
	}
}

func TestHardwareQuickSettingsOfferSynthesizersWithoutVoices(t *testing.T) {
	settings := config.DefaultSettings()
	settings.SpeechServerFactory = "hardwarefactory"
	settings.SpeechOutputModule = "doubletalk"
	settings.HardwareSpeechDevice = "/dev/fixture-synth"
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, nil)
	worker.discover = func(context.Context, string) (speech.Catalog, error) {
		t.Fatal("hardware speech discovered Speech Dispatcher voices")
		return nil, nil
	}
	var messages []string
	worker.announce = func(text string) { messages = append(messages, text) }
	for _, want := range []string{"Rate 0", "Pitch 0", "Volume 100", "Voice profile Default", "Hardware synthesizer doubletalk"} {
		worker.handleSpeechCommand(t.Context(), input.SelectNextSpeechSetting)
		if got := messages[len(messages)-1]; got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}

func TestQuickSpeechESpeakLocale(t *testing.T) {
	voices := []speech.Voice{
		{Name: "de+max", Language: "de"},
		{Name: "en-us+max", Language: "en-us"},
		{Name: "en-gb", Language: "en-gb"},
		{Name: "en-us", Language: "en-us", Variant: "male"},
		{Name: "en", Language: "en"},
		{Name: "en-us+Storm", Language: "en-us"},
	}
	for _, tc := range []struct {
		name, all, messages, lang, module string
		want                              []string
	}{
		{"exact", "en_US.UTF-8", "de_DE", "en_GB", "espeak-ng", []string{"en-us", "en-us+max", "en-us+Storm"}},
		{"messages", "", "en_US@custom", "de_DE", "espeak-ng", []string{"en-us", "en-us+max", "en-us+Storm"}},
		{"lang", "", "", "en-GB.UTF-8", "espeak-ng", []string{"en-gb"}},
		{"language fallback", "en_AU", "", "", "espeak-ng", []string{"en"}},
		{"C fallback", "C.UTF-8", "", "", "espeak-ng", []string{"en-us", "en-us+max", "en-us+Storm"}},
		{"missing locale", "", "", "", "espeak-ng", []string{"en-us", "en-us+max", "en-us+Storm"}},
		{"unavailable language", "zz_ZZ", "", "", "espeak-ng", []string{"de+max", "en-us+max", "en-gb", "en-us", "en", "en-us+Storm"}},
		{"other module", "en_US", "", "", "other", []string{"de+max", "en-us+max", "en-gb", "en-us", "en", "en-us+Storm"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LC_ALL", tc.all)
			t.Setenv("LC_MESSAGES", tc.messages)
			t.Setenv("LANG", tc.lang)
			got := quickSpeechVoices(tc.module, voices)
			if len(got) != len(tc.want) {
				t.Fatalf("voices = %v, want %v", got, tc.want)
			}
			for i, want := range tc.want {
				if got[i].Name != want {
					t.Fatalf("voices = %v, want %v", got, tc.want)
				}
			}
			if voices[0].Name != "de+max" || voices[3].Name != "en-us" {
				t.Fatal("catalog mutated")
			}
		})
	}
}

func TestSpeechShortcutESpeakDefaultAndVariants(t *testing.T) {
	t.Setenv("LC_ALL", "en_US.UTF-8")
	var applied speech.Settings
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), config.DefaultSettings(), settingsUpdateFunc(func(_ context.Context, next speech.Settings) error {
		applied = next
		return nil
	}))
	worker.catalog = speech.Catalog{"espeak-ng": {
		{Name: "de", Language: "de"},
		{Name: "en-us+max", Language: "en-us"},
		{Name: "en-us", Language: "en-us"},
		{Name: "fr", Language: "fr"},
	}}
	selectQuickSetting(t, worker, "speech.module")
	worker.handleSpeechCommand(context.Background(), input.IncreaseSpeechSetting)
	if applied.OutputModule != "espeak-ng" || applied.SynthesisVoice != "en-us" || applied.Language != "en-us" {
		t.Fatalf("module switch: %+v", applied)
	}
	selectQuickSetting(t, worker, "speech.voice")
	// Voices wrap through the module default, as in Fenrir.
	for _, tc := range []struct {
		command input.Command
		want    string
	}{
		{input.IncreaseSpeechSetting, "en-us+max"},
		{input.IncreaseSpeechSetting, ""},
		{input.DecreaseSpeechSetting, "en-us+max"},
		{input.DecreaseSpeechSetting, "en-us"},
	} {
		worker.handleSpeechCommand(context.Background(), tc.command)
		if applied.SynthesisVoice != tc.want {
			t.Fatalf("voice = %q, want %q", applied.SynthesisVoice, tc.want)
		}
	}
}

func TestQuickSettingsRetainPartialDiscovery(t *testing.T) {
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), config.DefaultSettings(), nil)
	worker.discover = func(context.Context, string) (speech.Catalog, error) {
		return speech.Catalog{"working": {{Name: "Voice", Language: "en"}}}, errors.New("another module failed")
	}
	host := &quickSettingsHost{worker: worker, ctx: t.Context(), settings: worker.settings}
	options := host.Options(quicksettings.Entry{ID: "speech.module"})
	if host.unavailable != "" || len(options) != 2 || options[1].ID != "working" {
		t.Fatal(options, host.unavailable)
	}
}

func TestQuickSpeechNamesBypassTranslation(t *testing.T) {
	settings := config.DefaultSettings()
	settings.SpeechOutputModule = "all"
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, nil)
	worker.catalog = speech.Catalog{"all": {{Name: "default", Language: "en"}}}
	host := &quickSettingsHost{worker: worker, ctx: t.Context(), settings: settings}
	menu := quicksettings.New(nil, quicksettings.Messages{Translate: func(text string) string { return "translated " + text }})
	for _, id := range []string{"module", "language", "voice"} {
		entry := quicksettings.Entry{ID: "speech." + id, Kind: quicksettings.Choice}
		options := host.Options(entry)
		if len(options) != 2 {
			t.Fatal(id, options)
		}
		if got := menu.Describe(entry, quicksettings.Value{Choice: options[1].ID}, options); got != options[1].Label {
			t.Fatalf("%s name translated: %q", id, got)
		}
		if got := menu.Describe(entry, quicksettings.Value{}, options); got != "translated default" {
			t.Fatalf("%s default label not translated: %q", id, got)
		}
	}
}

func TestQuickSpeechLanguageFiltersVoicesAndKeepsDefaultLanguage(t *testing.T) {
	settings := config.DefaultSettings()
	settings.Path = filepath.Join(t.TempDir(), "settings.toml")
	settings.SpeechOutputModule = "espeak-ng"
	settings.DefaultVoice.Family = &config.VoiceFamily{Name: "English", Lang: "en"}
	store, err := config.NewStore(settings.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(settings.Path)
	if err != nil {
		t.Fatal(err)
	}
	var applied speech.Settings
	var updateError error
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, settingsUpdateFunc(func(_ context.Context, next speech.Settings) error {
		if updateError != nil {
			return updateError
		}
		applied = next
		return nil
	}))
	worker.catalog = speech.Catalog{"espeak-ng": {
		{Name: "English", Language: "en"},
		{Name: "German+variant", Language: "de"},
		{Name: "German", Language: "de"},
		{Name: "French", Language: "fr"},
	}}
	catalog := worker.catalog
	worker.discover = func(context.Context, string) (speech.Catalog, error) { return catalog, nil }
	message := ""
	worker.announce = func(text string) { message = text }
	selectQuickSetting(t, worker, "speech.language")
	host := &quickSettingsHost{worker: worker, ctx: t.Context(), settings: worker.settings}
	languages := host.Options(quicksettings.Entry{ID: "speech.language"})
	if len(languages) != 4 {
		t.Fatal("languages not deduplicated", languages)
	}
	worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
	if applied.Language != "de" || applied.SynthesisVoice != "" || message != "de" {
		t.Fatal(applied, message)
	}
	host.settings = worker.settings
	voices := host.Options(quicksettings.Entry{ID: "speech.voice"})
	if len(voices) != 3 || voices[1].Label != "German" || voices[2].Label != "German+variant" {
		t.Fatal(voices)
	}
	worker.handleSpeechCommand(t.Context(), input.SelectNextSpeechSetting)
	worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
	if applied.Language != "de" || applied.SynthesisVoice != "German" {
		t.Fatal(applied)
	}
	worker.handleSpeechCommand(t.Context(), input.DecreaseSpeechSetting)
	if applied.Language != "de" || applied.SynthesisVoice != "" {
		t.Fatal("default voice lost selected language", applied)
	}
	selectQuickSetting(t, worker, "speech.language")
	updateError = errors.New("selection failed")
	worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
	if quickVoiceLanguage(worker.settings.DefaultVoice.Family) != "de" || message != "Speech-dispatcher language was not changed" {
		t.Fatal(worker.settings.DefaultVoice.Family, message)
	}
	contents, err := os.ReadFile(settings.Path)
	if err != nil || string(contents) != string(original) {
		t.Fatal("temporary selection changed settings file", err)
	}
	restarted, err := store.Load()
	if err != nil || restarted.DefaultVoice.Family.Lang != "en" || restarted.DefaultVoice.Family.Name != "English" {
		t.Fatal("restart did not restore saved selection", restarted.DefaultVoice.Family, err)
	}
	updateError = nil
	worker.handleSpeechCommand(t.Context(), input.SaveSpeechSettings)
	saved, err := store.Load()
	if err != nil || saved.DefaultVoice.Family.Lang != "de" || saved.DefaultVoice.Family.Name != "" {
		t.Fatal("explicit save lost language", saved.DefaultVoice.Family, err)
	}
	worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
	worker.handleSpeechCommand(t.Context(), input.IncreaseSpeechSetting)
	if applied.Language != "" || applied.SynthesisVoice != "" || worker.settings.DefaultVoice.Family != nil {
		t.Fatal("language default did not reset selection", applied)
	}
}

func TestToggleTouchScreenCommandFlipsTheSessionSetting(t *testing.T) {
	settings := config.DefaultSettings()
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, settingsUpdateFunc(func(context.Context, speech.Settings) error {
		return nil
	}))
	worker.catalog = speech.Catalog{"": {{Name: "default", Language: "en"}}}
	worker.live = &liveSettings{}
	worker.live.Store(settings)
	var messages []string
	worker.announce = func(text string) { messages = append(messages, text) }
	worker.handleSpeechCommand(t.Context(), input.ToggleTouchScreen)
	if !worker.live.Load().Reading.EnableTouchScreen || !worker.globalSettings.Reading.EnableTouchScreen ||
		messages[len(messages)-1] != "Touch screen on" {
		t.Fatalf("first toggle: live %v, global %v, said %q", worker.live.Load().Reading.EnableTouchScreen,
			worker.globalSettings.Reading.EnableTouchScreen, messages[len(messages)-1])
	}
	worker.handleSpeechCommand(t.Context(), input.ToggleTouchScreen)
	if worker.live.Load().Reading.EnableTouchScreen || messages[len(messages)-1] != "Touch screen off" {
		t.Fatalf("second toggle: live %v, said %q", worker.live.Load().Reading.EnableTouchScreen, messages[len(messages)-1])
	}
}
