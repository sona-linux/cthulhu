// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package config

// SetCapitalizationStyle adapts the old exclusive choice to independent cues.
// Pitch has always been configured separately and is left untouched.
func (settings *Settings) SetCapitalizationStyle(style string) {
	settings.CapitalizationStyle = style
	settings.BeepForCapitals = style == "icon"
	settings.SayCapForCapitals = style == "spell"
}
