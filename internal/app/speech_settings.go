// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/speech"
	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
	"git.stormux.org/storm/screenreader-common/quicksettings"
	sd "git.stormux.org/storm/screenreader-common/speechdispatcher"
	"git.stormux.org/storm/screenreader-common/voiceprofiles"
)

// Use the settings worker's bounded mailbox, keeping discovery, disk writes,
// and speech connection replacement off the input and focus paths.
func (worker *preferencesWorker) SpeechCommand(command input.Command) {
	worker.TrySpeechCommand(command)
}

func (worker *preferencesWorker) TrySpeechCommand(command input.Command) bool {
	select {
	case worker.speechCommands <- command:
		return true
	default:
		return false
	}
}

func (worker *preferencesWorker) announceSpeechSetting(message string) {
	if worker.announce != nil {
		worker.announce(message)
	}
}

func (worker *preferencesWorker) handleSpeechCommand(ctx context.Context, command input.Command) {
	if command == input.CycleProgressBarOutput {
		worker.cycleProgressOutput()
		return
	}
	if command == input.ToggleLiveRegions {
		worker.toggleQuickSetting(ctx, "reading.live-regions", "Live regions")
		return
	}
	if command == input.ToggleSingleLetters {
		worker.toggleSingleLetters()
		return
	}
	if command == input.ToggleTouchScreen {
		worker.toggleQuickSetting(ctx, "reading.touch-screen", "Touch screen")
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if command == input.SaveSpeechSettings {
		store, err := config.NewStore(worker.globalSettings.Path)
		if err == nil {
			err = store.Save(worker.globalSettings)
		}
		if err != nil {
			worker.logger.Warn("save speech settings", "error", err)
			worker.announceSpeechSetting("Speech settings could not be saved")
		} else {
			worker.announceSpeechSetting("Speech settings saved")
		}
		return
	}
	worker.syncExtensions(ctx)
	quickCommand, ok := quickSettingCommands[command]
	if !ok {
		return
	}
	host := &quickSettingsHost{worker: worker, ctx: ctx, settings: worker.effectiveSettings(worker.settings)}
	if worker.quickMenu == nil {
		worker.quickMenu = quicksettings.New(nil, quicksettings.Messages{Translate: i18n.T})
	}
	if !worker.quickMenu.Replace(host.categories()) && quicksettings.IsValueChange(quickCommand) {
		worker.announceSpeechSetting("The selected setting is no longer available")
		return
	}
	result := worker.quickMenu.Handle(quickCommand, host)
	if host.unavailable != "" {
		worker.announceSpeechSetting(host.unavailable)
		return
	}
	if result.Changed {
		if !worker.applyQuickSetting(ctx, host, result) {
			return
		}
	}
	worker.announceSpeechSetting(result.Text)
}

// toggleQuickSetting flips one boolean quick setting from a direct command,
// exactly as choosing it in the speech settings menu would: for this session
// until speech settings are saved.
func (worker *preferencesWorker) toggleQuickSetting(ctx context.Context, id, label string) {
	toggle, ok := quickToggleByID(id)
	if !ok {
		return
	}
	host := &quickSettingsHost{worker: worker, ctx: ctx, settings: worker.effectiveSettings(worker.settings)}
	enabled := !*toggle.field(&host.settings)
	result := quicksettings.Result{Entry: quicksettings.Entry{ID: id, Label: label, Kind: quicksettings.Toggle},
		Value: quicksettings.Value{Checked: enabled}, Changed: true, Available: true}
	if !worker.applyQuickSetting(ctx, host, result) {
		return
	}
	if enabled {
		worker.announceSpeechSetting(label + " on")
	} else {
		worker.announceSpeechSetting(label + " off")
	}
}

// quickVoiceStep matches Fenrir: 5% of Speech Dispatcher's -100..100 scale.
const quickVoiceStep = 10

var quickSettingCommands = map[input.Command]quicksettings.Command{
	input.SelectPreviousSpeechSetting:  quicksettings.PreviousEntry,
	input.SelectNextSpeechSetting:      quicksettings.NextEntry,
	input.DecreaseSpeechSetting:        quicksettings.PreviousValue,
	input.IncreaseSpeechSetting:        quicksettings.NextValue,
	input.SelectPreviousSpeechCategory: quicksettings.PreviousCategory,
	input.SelectNextSpeechCategory:     quicksettings.NextCategory,
}

var hardwareSynthesizers = []string{"litetalk", "doubletalk", "tripletalk", "dectalk", "dectalk-usb"}

// quickToggle is one boolean setting in the Reading or Keyboard category.
type quickToggle struct {
	id, label string
	field     func(*config.Settings) *bool
}

var quickReadingToggles = []quickToggle{
	{"reading.raise-pitch-for-capitals", "Raise pitch for capital letters", func(s *config.Settings) *bool { return &s.RaisePitchForCapitals }},
	{"reading.numbers-as-digits", "Speak numbers as digits", func(s *config.Settings) *bool { return &s.Reading.SpeakNumbersAsDigits }},
	{"reading.blank-lines", "Speak blank lines", func(s *config.Settings) *bool { return &s.Reading.SpeakBlankLines }},
	{"reading.only-displayed-text", "Only speak displayed text", func(s *config.Settings) *bool { return &s.Reading.OnlySpeakDisplayedText }},
	{"reading.misspelled-indicator", "Report spelling and grammar errors", func(s *config.Settings) *bool { return &s.Reading.SpeakMisspelledIndicator }},
	{"reading.color-names", "Use color names", func(s *config.Settings) *bool { return &s.Reading.UseColorNames }},
	{"reading.live-regions", "Live regions", func(s *config.Settings) *bool { return &s.Reading.PresentLiveRegions }},
	{"reading.tooltips", "Present tooltips", func(s *config.Settings) *bool { return &s.Reading.PresentTooltips }},
	{"reading.mouse-review", "Mouse review", func(s *config.Settings) *bool { return &s.Reading.EnableMouseReview }},
	{"reading.touch-screen", "Touch screen", func(s *config.Settings) *bool { return &s.Reading.EnableTouchScreen }},
	{"reading.clipboard-changes", "Automatically read clipboard changes", func(s *config.Settings) *bool { return &s.Reading.AutomaticallyReadClipboardChanges }},
	{"reading.title-changes", "Automatically read title changes", func(s *config.Settings) *bool { return &s.Reading.AutomaticallyReadTitleChanges }},
	{"reading.tutorial-messages", "Tutorial messages", func(s *config.Settings) *bool { return &s.Reading.EnableTutorialMessages }},
	{"reading.full-row-document-table", "Read full row in document tables", func(s *config.Settings) *bool { return &s.Reading.ReadFullRowInDocumentTable }},
}

var quickKeyboardToggles = []quickToggle{
	{"keyboard.key-echo", "Key echo", func(s *config.Settings) *bool { return &s.EnableKeyEcho }},
	{"keyboard.character-echo", "Character echo", func(s *config.Settings) *bool { return &s.EnableEchoByCharacter }},
	{"keyboard.word-echo", "Word echo", func(s *config.Settings) *bool { return &s.EnableEchoByWord }},
	{"keyboard.sentence-echo", "Sentence echo", func(s *config.Settings) *bool { return &s.EnableEchoBySentence }},
}

var quickPunctuation = []quicksettings.Option{{ID: "0", Label: "all"}, {ID: "1", Label: "most"}, {ID: "2", Label: "some"}, {ID: "3", Label: "none"}}
var quickIndentation = []quicksettings.Option{{ID: "none", Label: "none"}, {ID: "speech", Label: "speech"}, {ID: "beeps", Label: "beeps"}, {ID: "both", Label: "speech and beeps"}}

func quickToggleByID(id string) (quickToggle, bool) {
	for _, toggle := range append(append([]quickToggle(nil), quickReadingToggles...), quickKeyboardToggles...) {
		if toggle.id == id {
			return toggle, true
		}
	}
	return quickToggle{}, false
}

// quickSettingsHost describes Cthulhu's settings to the shared menu for one
// command. Discovery failures are reported once instead of an option list.
type quickSettingsHost struct {
	worker      *preferencesWorker
	ctx         context.Context
	settings    config.Settings
	extensions  map[string]readerQuickSetting
	unavailable string
}

func (host *quickSettingsHost) hardware() bool {
	return host.settings.SpeechServerFactory == "hardwarefactory"
}

func (host *quickSettingsHost) categories() []quicksettings.Category {
	// Match the preferences order: synthesizer and voice, then rate, pitch
	// and volume, then saved profiles.
	var voice []quicksettings.Entry
	if host.hardware() {
		voice = append(voice, quicksettings.Entry{ID: "speech.module", Label: "Hardware synthesizer", Kind: quicksettings.Choice})
	} else {
		voice = append(voice,
			quicksettings.Entry{ID: "speech.module", Label: "Speech-dispatcher module", Kind: quicksettings.Choice, EmptyIsDefault: true},
			quicksettings.Entry{ID: "speech.language", Label: "Speech-dispatcher language", Kind: quicksettings.Choice, EmptyIsDefault: true},
			quicksettings.Entry{ID: "speech.voice", Label: "Speech-dispatcher voice", Kind: quicksettings.Choice, EmptyIsDefault: true})
	}
	voice = append(voice,
		quicksettings.Entry{ID: "speech.rate", Label: "Rate", Kind: quicksettings.Range, Min: -100, Max: 100, Step: quickVoiceStep},
		quicksettings.Entry{ID: "speech.pitch", Label: "Pitch", Kind: quicksettings.Range, Min: -100, Max: 100, Step: quickVoiceStep},
		quicksettings.Entry{ID: "speech.volume", Label: "Volume", Kind: quicksettings.Range, Min: -100, Max: 100, Step: quickVoiceStep})
	// Always offered so "Default" can restore the saved voice without profiles.
	voice = append(voice, quicksettings.Entry{ID: "speech.profile", Label: "Voice profile", Kind: quicksettings.Choice})
	reading := []quicksettings.Entry{
		{ID: "reading.punctuation", Label: "Punctuation level", Kind: quicksettings.Choice},
		{ID: "reading.indentation", Label: "Indentation", Kind: quicksettings.Choice},
	}
	for _, toggle := range quickReadingToggles {
		reading = append(reading, quicksettings.Entry{ID: toggle.id, Label: toggle.label, Kind: quicksettings.Toggle})
	}
	var keyboard []quicksettings.Entry
	for _, toggle := range quickKeyboardToggles {
		keyboard = append(keyboard, quicksettings.Entry{ID: toggle.id, Label: toggle.label, Kind: quicksettings.Toggle})
	}
	var tentacles []quicksettings.Entry
	host.extensions = make(map[string]readerQuickSetting)
	for _, setting := range host.worker.quickSettings() {
		id := "tentacle." + setting.key
		host.extensions[id] = setting
		tentacles = append(tentacles, quicksettings.Entry{ID: id, Label: setting.setting.Label, Kind: quicksettings.Choice})
	}
	return []quicksettings.Category{
		{ID: "speech", Label: "Speech", Entries: voice},
		{ID: "reading", Label: "Reading", Entries: reading},
		{ID: "keyboard", Label: "Keyboard", Entries: keyboard},
		{ID: "tentacles", Label: "Tentacles", Entries: tentacles},
	}
}

func voiceOptionID(family *config.VoiceFamily) string {
	if family == nil || family.Name == "" {
		return ""
	}
	return family.Name + "\x00" + family.Lang + "\x00" + family.Variant
}

func quickVoiceLanguage(family *config.VoiceFamily) string {
	if family == nil {
		return ""
	}
	return strings.TrimSuffix(family.Lang+"-"+family.Dialect, "-")
}

func (host *quickSettingsHost) Value(entry quicksettings.Entry) quicksettings.Value {
	settings := host.settings
	number := func(value *float64, fallback int) quicksettings.Value {
		if value == nil {
			return quicksettings.Value{Number: fallback}
		}
		return quicksettings.Value{Number: int(math.Round(*value))}
	}
	switch entry.ID {
	case "speech.profile":
		return quicksettings.Value{Choice: host.voiceProfileChoice(settings)}
	case "speech.rate":
		return number(settings.DefaultVoice.Rate, 0)
	case "speech.pitch":
		return number(settings.DefaultVoice.AveragePitch, 0)
	case "speech.volume":
		return number(settings.DefaultVoice.Gain, 100)
	case "speech.module":
		return quicksettings.Value{Choice: settings.SpeechOutputModule}
	case "speech.language":
		return quicksettings.Value{Choice: quickVoiceLanguage(settings.DefaultVoice.Family)}
	case "speech.voice":
		return quicksettings.Value{Choice: voiceOptionID(settings.DefaultVoice.Family)}
	case "reading.punctuation":
		return quicksettings.Value{Choice: strconv.Itoa(settings.VerbalizePunctuationStyle)}
	case "reading.indentation":
		mode := settings.Reading.IndentationPresentationMode
		if mode == "" {
			mode = "speech"
		}
		if !settings.Reading.EnableIndentation {
			mode = "none"
		}
		return quicksettings.Value{Choice: mode}
	}
	if toggle, ok := quickToggleByID(entry.ID); ok {
		return quicksettings.Value{Checked: *toggle.field(&settings)}
	}
	if setting, ok := host.extensions[entry.ID]; ok {
		return quicksettings.Value{Choice: setting.setting.Selected}
	}
	return quicksettings.Value{}
}

func (host *quickSettingsHost) catalog() bool {
	if host.worker.catalog != nil {
		return true
	}
	catalog, err := host.worker.discover(host.ctx, host.worker.socket)
	if err != nil && len(catalog) == 0 {
		host.unavailable = "Speech settings unavailable"
		return false
	}
	host.worker.catalog = catalog
	return true
}

func (host *quickSettingsHost) Options(entry quicksettings.Entry) []quicksettings.Option {
	switch entry.ID {
	case "speech.profile":
		return host.settings.VoiceProfiles.QuickOptions(config.PrimaryVoice(host.settings), host.savedVoiceProfile())
	case "speech.module":
		var options []quicksettings.Option
		if host.hardware() {
			for _, module := range hardwareSynthesizers {
				options = append(options, quicksettings.Option{ID: module, Label: module, Literal: true})
			}
			return options
		}
		if !host.catalog() {
			return nil
		}
		options = []quicksettings.Option{{ID: "", Label: "default"}}
		for module := range host.worker.catalog {
			if module != "" {
				options = append(options, quicksettings.Option{ID: module, Label: module, Literal: true})
			}
		}
		sort.Slice(options[1:], func(i, j int) bool { return options[1+i].ID < options[1+j].ID })
		return options
	case "speech.language":
		if !host.catalog() {
			return nil
		}
		options := []quicksettings.Option{{ID: "", Label: "default"}}
		seen := map[string]bool{}
		for _, voice := range host.worker.catalog[host.settings.SpeechOutputModule] {
			language := voice.Language
			normalized := sd.NormalizeLanguage(language)
			if language != "" && !seen[normalized] {
				seen[normalized] = true
				options = append(options, quicksettings.Option{ID: language, Label: language, Literal: true})
			}
		}
		return options
	case "speech.voice":
		if !host.catalog() {
			return nil
		}
		options := []quicksettings.Option{{ID: "", Label: "default"}}
		voices := host.worker.catalog[host.settings.SpeechOutputModule]
		if language := quickVoiceLanguage(host.settings.DefaultVoice.Family); language != "" {
			voices = sd.LanguageVoices(voices, language)
		} else {
			voices = quickSpeechVoices(host.settings.SpeechOutputModule, voices)
		}
		for _, voice := range voices {
			options = append(options, quicksettings.Option{ID: voiceOptionID(&config.VoiceFamily{Name: voice.Name, Lang: voice.Language, Variant: voice.Variant}), Label: voice.Name, Literal: true})
		}
		return options
	case "reading.punctuation":
		return quickPunctuation
	case "reading.indentation":
		return quickIndentation
	}
	if setting, ok := host.extensions[entry.ID]; ok {
		var options []quicksettings.Option
		for _, option := range setting.setting.Options {
			if !option.Disabled {
				options = append(options, quicksettings.Option{ID: option.ID, Label: option.Label})
			}
		}
		return options
	}
	return nil
}

// set writes one quick value into settings and reports whether speech must be
// reconfigured for it.
func (host *quickSettingsHost) set(settings *config.Settings, entry quicksettings.Entry, value quicksettings.Value) bool {
	number := float64(value.Number)
	switch entry.ID {
	case "speech.rate":
		settings.DefaultVoice.Rate = &number
	case "speech.pitch":
		settings.DefaultVoice.AveragePitch = &number
	case "speech.volume":
		settings.DefaultVoice.Gain = &number
	case "speech.module":
		// A voice belongs to its module. Start with the first voice for the
		// user's locale so eSpeak NG keeps the expected dialect.
		settings.SpeechOutputModule = value.Choice
		if !host.hardware() {
			settings.DefaultVoice.Family = nil
			if voices := quickSpeechVoices(value.Choice, host.worker.catalog[value.Choice]); len(voices) > 0 {
				settings.DefaultVoice.Family = &config.VoiceFamily{Name: voices[0].Name, Lang: voices[0].Language, Variant: voices[0].Variant}
			}
		}
	case "speech.language":
		settings.DefaultVoice.Family = nil
		if value.Choice != "" {
			settings.DefaultVoice.Family = &config.VoiceFamily{Lang: value.Choice}
		}
	case "speech.voice":
		language := quickVoiceLanguage(settings.DefaultVoice.Family)
		settings.DefaultVoice.Family = nil
		if language != "" {
			settings.DefaultVoice.Family = &config.VoiceFamily{Lang: language}
		}
		for _, voice := range host.worker.catalog[settings.SpeechOutputModule] {
			family := &config.VoiceFamily{Name: voice.Name, Lang: voice.Language, Variant: voice.Variant}
			if voiceOptionID(family) == value.Choice {
				settings.DefaultVoice.Family = family
				break
			}
		}
	case "reading.punctuation":
		settings.VerbalizePunctuationStyle, _ = strconv.Atoi(value.Choice)
	case "reading.indentation":
		settings.Reading.EnableIndentation = value.Choice != "none"
		if value.Choice != "none" {
			settings.Reading.IndentationPresentationMode = value.Choice
		}
		return false
	default:
		if toggle, ok := quickToggleByID(entry.ID); ok {
			*toggle.field(settings) = value.Checked
			return entry.ID == "reading.raise-pitch-for-capitals"
		}
		return false
	}
	return true
}

// applyQuickSetting applies one change for this session. Speech changes are
// validated by reconfiguring speech first; failures leave settings unchanged.
func (worker *preferencesWorker) applyQuickSetting(ctx context.Context, host *quickSettingsHost, result quicksettings.Result) bool {
	if setting, ok := host.extensions[result.Entry.ID]; ok {
		return worker.handleExtensionQuick(ctx, setting, result.Value.Choice)
	}
	next := host.settings
	var speechChanged bool
	if result.Entry.ID == "speech.profile" {
		p, ok := next.VoiceProfiles.QuickProfile(result.Value.Choice, host.savedVoiceProfile())
		if !ok {
			worker.announceSpeechSetting("Choose a saved voice profile")
			return false
		}
		var err error
		next, err = config.ApplyPrimaryVoice(next, p)
		if err != nil {
			worker.announceSpeechSetting("Voice profile was not changed: " + err.Error())
			return false
		}
		speechChanged = true
	} else {
		speechChanged = host.set(&next, result.Entry, result.Value)
	}
	err := config.Validate(next)
	if err == nil && speechChanged {
		err = worker.updateSpeech(ctx, next)
	}
	if err != nil {
		worker.logger.Warn("adjust quick setting", "setting", result.Entry.ID, "error", err)
		worker.catalog = nil
		worker.announceSpeechSetting(result.Entry.Label + " was not changed")
		return false
	}
	if worker.speechOverride != nil && speechChanged {
		value := tentaclewire.SpeechFromSettings(next)
		worker.speechOverride = &value
	}
	if worker.speechOverride == nil || !speechChanged {
		if worker.quickSpeech.adjusted == nil {
			worker.quickSpeech.adjusted = make(map[string]bool)
		}
		if result.Entry.ID == "speech.profile" {
			for _, id := range []string{"speech.rate", "speech.pitch", "speech.volume", "speech.module", "speech.language", "speech.voice"} {
				delete(worker.quickSpeech.adjusted, id)
			}
		}
		worker.quickSpeech.settings = next
		worker.quickSpeech.adjusted[result.Entry.ID] = true
		change := quickSpeechSettings{settings: next, adjusted: map[string]bool{result.Entry.ID: true}}
		global := change.apply(worker.globalSettings)
		for application, settings := range worker.appSettings {
			worker.appSettings[application] = config.RebaseApplicationSettings(worker.globalSettings, global, settings)
		}
		worker.setGlobalSettings(global)
		worker.settings = change.apply(worker.settings)
	}
	if worker.live != nil {
		worker.live.Store(next)
	}
	return true
}

// The preferences worker owns these session-only choices. Apply them after
// resolving an application profile so window switches cannot undo a shortcut.
// Explicit preferences Apply or reader exit ends this override; saving does not.
type quickSpeechSettings struct {
	settings config.Settings
	adjusted map[string]bool
}

func (quick quickSpeechSettings) apply(settings config.Settings) config.Settings {
	host := &quickSettingsHost{settings: quick.settings}
	for _, id := range sortedQuickIDs(quick.adjusted) {
		entry := quicksettings.Entry{ID: id}
		if _, ok := quickToggleByID(id); ok {
			entry.Kind = quicksettings.Toggle
		}
		value := host.Value(entry)
		if id == "speech.profile" {
			settings.SpeechServerFactory = quick.settings.SpeechServerFactory
			settings.SpeechOutputModule = quick.settings.SpeechOutputModule
			settings.HardwareSpeechDevice = quick.settings.HardwareSpeechDevice
			settings.HardwareSpeechBaudRate = quick.settings.HardwareSpeechBaudRate
			settings.DefaultVoice = quick.settings.DefaultVoice
			continue
		}
		if id == "speech.module" || id == "speech.language" || id == "speech.voice" {
			// A voice belongs to its synthesizer, and a hardware synthesizer also
			// needs its transport. Keep this selection valid across app profiles.
			settings.SpeechServerFactory = quick.settings.SpeechServerFactory
			settings.SpeechOutputModule = quick.settings.SpeechOutputModule
			settings.HardwareSpeechDevice = quick.settings.HardwareSpeechDevice
			settings.HardwareSpeechBaudRate = quick.settings.HardwareSpeechBaudRate
			settings.DefaultVoice.Family = quick.settings.DefaultVoice.Family
			continue
		}
		host.set(&settings, entry, value)
	}
	return settings
}

func sortedQuickIDs(ids map[string]bool) []string {
	result := make([]string, 0, len(ids))
	for id := range ids {
		result = append(result, id)
	}
	sort.Strings(result)
	// Apply the preset before individual adjustments.
	for index, id := range result {
		if id == "speech.profile" {
			result = append([]string{id}, append(result[:index], result[index+1:]...)...)
			break
		}
	}
	return result
}

// Keep eSpeak NG's language/variant cross product manageable in quick settings.
// Prefer an exact dialect, then a language-only voice if that dialect is absent.
// Unknown languages retain the catalog so the user can still select a voice.
func quickSpeechVoices(module string, voices []speech.Voice) []speech.Voice {
	if !strings.Contains(strings.ToLower(module), "espeak-ng") {
		return voices
	}
	return speech.LocaleVoices(voices)
}

// voiceProfileChoice names the matching profile, then the saved voice, and
// otherwise reports a custom session voice.
func (host *quickSettingsHost) voiceProfileChoice(settings config.Settings) string {
	return settings.VoiceProfiles.QuickChoice(config.PrimaryVoice(settings), host.savedVoiceProfile())
}

func (host *quickSettingsHost) savedVoiceProfile() *voiceprofiles.Profile {
	if host.worker == nil {
		return nil
	}
	return host.worker.savedVoiceProfile()
}

// savedVoiceProfile is the voice quick settings "Default" restores: the focused
// application's saved voice when it has its own, otherwise the global voice
// from startup or the last explicit Apply.
func (worker *preferencesWorker) savedVoiceProfile() *voiceprofiles.Profile {
	saved, ok := worker.savedApplications[worker.activeApp]
	if worker.savedVoice == nil || !ok {
		return worker.savedVoice
	}
	// Rebase onto the saved global voice so an application that inherits the
	// global voice keeps following it.
	global, err := config.ApplyPrimaryVoice(saved.global, *worker.savedVoice)
	if err != nil {
		global = saved.global
	}
	voice := config.PrimaryVoice(worker.effectiveSettings(config.RebaseApplicationSettings(saved.global, global, saved.application)))
	return &voice
}

// rememberSavedVoice records the voice that quick settings "Default"
// restores after an explicit Apply. An application Apply records only that
// application's saved settings, over the global settings it was edited from.
func (worker *preferencesWorker) rememberSavedVoice(settings config.Settings, application string) {
	if application != "" {
		worker.rememberApplication(application, worker.globalSettings, settings)
		return
	}
	saved := config.PrimaryVoice(worker.effectiveSettings(settings))
	worker.savedVoice = &saved
}

func (worker *preferencesWorker) rememberApplication(application string, global, settings config.Settings) {
	if worker.savedApplications == nil {
		worker.savedApplications = make(map[string]savedApplicationSettings)
	}
	worker.savedApplications[application] = savedApplicationSettings{global: global, application: settings}
}
