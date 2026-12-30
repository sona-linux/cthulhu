// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"path/filepath"
	"testing"
)

func TestSpellingDialogSettingsDefaultsAndPersistence(t *testing.T) {
	omitted, err := Load(writeConfig(t, "schema-version = 2\nactive-profile = 'default'\n[profiles.default]\n"))
	if err != nil || !omitted.Reading.SpellMisspelledWord || omitted.Reading.SpeakMisspelledSentence {
		t.Fatalf("omitted settings = %t, %t, %v", omitted.Reading.SpellMisspelledWord, omitted.Reading.SpeakMisspelledSentence, err)
	}
	store, err := NewStore(filepath.Join(t.TempDir(), "settings.toml"))
	if err != nil {
		t.Fatal(err)
	}
	settings := DefaultSettings()
	settings.Reading.SpellMisspelledWord, settings.Reading.SpeakMisspelledSentence = false, true
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || loaded.Reading.SpellMisspelledWord || !loaded.Reading.SpeakMisspelledSentence {
		t.Fatalf("saved settings = %t, %t, %v", loaded.Reading.SpellMisspelledWord, loaded.Reading.SpeakMisspelledSentence, err)
	}
}
