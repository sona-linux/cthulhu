// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package preferences

import (
	"git.stormux.org/storm/cthulhu/internal/braille"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/speech"
	ui "git.stormux.org/storm/screenreader-common/internalui"
	"git.stormux.org/storm/screenreader-common/voiceprofiles"
)

// uiSession lives for one helper window. Only the locked GTK thread in Run
// accesses these fields; pipe readers deliver immutable responses by channel.
type uiSession struct {
	profiles             voiceprofiles.Collection
	profileEditor        *voiceprofiles.Editor
	profileIndex         int
	profileControls      []ui.Control
	profileBase          Values
	profileVoice         *voiceprofiles.Profile
	profilePreview       *Values
	extensionPages       []ExtensionPage
	progressBar          config.ProgressBarSettings
	wine                 config.WineSettings
	wineEditable         bool
	application          bool // Editing one application, not global preferences.
	catalog              speech.Catalog
	speechDefaults       speech.Settings
	contractionTables    []braille.TableOption
	soundThemes          []string
	echoModules          []string
	echoFamilies         []*config.VoiceFamily
	activeEchoModule     string
	speechModules        []string
	speechLanguages      []string
	speechFamilies       []*config.VoiceFamily
	activeSpeechSystem   int
	softwareModule       string
	hardwareModule       string
	activeSpeechModule   string
	activeSpeechLanguage string
	voiceDrafts          [4]config.Voice
	activeVoiceType      int
	bindingDraft         []input.BindingOverride
	bindingRows          []input.BindingRow
	bindingLayout        int
}
