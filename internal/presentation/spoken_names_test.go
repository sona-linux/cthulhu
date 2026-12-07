// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package presentation

import (
	"os"
	"path/filepath"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/i18n"
)

func useTestCatalog(t *testing.T, po string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "xx", "LC_MESSAGES")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, i18n.Domain+".po"), []byte(po), 0o600); err != nil {
		t.Fatal(err)
	}
	previous := i18n.Use(i18n.New(root, "xx_YY.UTF-8"))
	t.Cleanup(func() { i18n.Use(previous) })
}

func TestFocusSpeechTranslatesRoleStateAndPosition(t *testing.T) {
	useTestCatalog(t, `msgid "check box"
msgstr "case"

msgid "not checked"
msgstr "non cochée"

msgid "{0} of {1}"
msgstr "{0} sur {1}"
`)
	options := DefaultOptions()
	reading := config.DefaultSettings().Reading
	reading.EnablePositionSpeaking = true
	options.Reading = &reading
	snapshot := atspi.Snapshot{Role: "check box", Name: "Sync", PositionInSet: 2, SetSize: 5}
	got := FocusTextWithOptions(snapshot, options)
	if got != "Sync, case, non cochée, 2 sur 5" {
		t.Fatalf("translated focus = %q", got)
	}
}

func TestSpokenNamesKeepUnknownValues(t *testing.T) {
	for _, value := range []string{"custom gauge", "", "kind=8"} {
		if SpokenRole(value) != value || SpokenState(value) != value {
			t.Fatalf("unknown value %q changed", value)
		}
	}
	if got := itemCountText(1); got != "1 item" {
		t.Fatal(got)
	}
	if got := itemCountText(3); got != "3 items" {
		t.Fatal(got)
	}
}

func TestDocumentReadingTranslatesSemanticsAndPreservesContent(t *testing.T) {
	useTestCatalog(t, `msgid "check box"
msgstr "case"

msgid "checked"
msgstr "cochée"

msgid "heading level {0}"
msgstr "titre niveau {0}"

msgid "blank"
msgstr "vide"

msgid "Updates"
msgstr "must not translate application content"
`)
	line := atspi.DocumentLine{Contents: []atspi.DocumentContent{
		{Snapshot: atspi.Snapshot{Path: "/check", Role: "check box", Checked: true}, Text: "Updates"},
		{Snapshot: atspi.Snapshot{Path: "/heading", Role: "heading", HeadingLevel: 2}, Text: "News"},
	}}
	if got := DocumentLineText(line); got != "Updates, case, cochée, News, titre niveau 2" {
		t.Fatalf("translated document line = %q", got)
	}
	options := DefaultOptions()
	reading := config.DefaultSettings().Reading
	reading.SpeakRoleBeforeContent = true
	options.Reading = &reading
	if got := DocumentLineTextWithOptions(line, options); got != "case, Updates, cochée, titre niveau 2, News" {
		t.Fatalf("role-first document line = %q", got)
	}
	reading.OnlySpeakDisplayedText = true
	if got := DocumentLineTextWithOptions(line, options); got != "Updates, News" {
		t.Fatalf("displayed document line = %q", got)
	}
	if got := DocumentLineText(atspi.DocumentLine{}); got != "vide" {
		t.Fatalf("translated blank line = %q", got)
	}
}

func TestSpokenRolesIncludeCommonNativeRoles(t *testing.T) {
	useTestCatalog(t, `msgid "menu item"
msgstr "élément de menu"

msgid "switch"
msgstr "interrupteur"

msgid "text"
msgstr "texte"

msgid "text frame"
msgstr "cadre de texte"

msgid "status bar"
msgstr "barre d'état"
`)
	for role, want := range map[string]string{
		"menu item": "élément de menu", "switch": "interrupteur", "text": "texte",
		"text frame": "cadre de texte", "status bar": "barre d'état",
	} {
		if got := SpokenRole(role); got != want {
			t.Errorf("SpokenRole(%q) = %q, want %q", role, got, want)
		}
	}
}

func TestContextLabelTranslatesLandmarkAndPreservesName(t *testing.T) {
	useTestCatalog(t, `msgid "navigation landmark"
msgstr "repère de navigation"

msgid "landmark"
msgstr "repère"

msgid "{0} {1}"
msgstr "{1}: {0}"

msgid "Menu"
msgstr "must not translate application name"
`)
	for _, trial := range []struct{ roles, want string }{
		{"navigation", "repère de navigation: Menu"},
		{" \t", "repère: Menu"},
	} {
		snapshot := atspi.Snapshot{Name: "Menu", Role: "landmark", XMLRoles: trial.roles}
		if got := ContextLabel(snapshot); got != trial.want {
			t.Errorf("ContextLabel(%q) = %q, want %q", trial.roles, got, trial.want)
		}
	}
}
