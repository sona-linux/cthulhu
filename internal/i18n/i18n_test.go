// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package i18n

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstalledCatalogTranslatesAndEnglishIsDefault(t *testing.T) {
	if got := T("Close"); got != "Close" {
		t.Fatal("translated before setup", got)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "xx", "LC_MESSAGES")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, Domain+".po"), []byte("msgid \"Close\"\nmsgstr \"xx-close\"\n\nmsgid \"{0} of {1}\"\nmsgstr \"{1}: {0}\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	previous := Use(New(root, "xx_YY.UTF-8"))
	t.Cleanup(func() { Use(previous) })
	if got := T("Close"); got != "xx-close" {
		t.Fatal(got)
	}
	if got := Format("{0} of {1}", "2", "5"); got != "5: 2" {
		t.Fatal(got)
	}
	// The bundled tree holds only the template until a language is added.
	if got := New(t.TempDir(), "de").T("Close"); got != "Close" {
		t.Fatal(got)
	}
}

func TestNFormatChoosesPluralBeforeFormatting(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "xx", "LC_MESSAGES")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	po := `msgid ""
msgstr "Content-Type: text/plain; charset=UTF-8\n"
"Plural-Forms: nplurals=3; plural=(n==1 ? 0 : n==2 ? 1 : 2);\n"

msgid "{0} item"
msgid_plural "{0} items"
msgstr[0] "one item"
msgstr[1] "pair {0}"
msgstr[2] "many {0}"

msgid "many {0}"
msgstr "must not translate twice"
`
	if err := os.WriteFile(filepath.Join(dir, Domain+".po"), []byte(po), 0o600); err != nil {
		t.Fatal(err)
	}
	previous := Use(New(root, "xx"))
	t.Cleanup(func() { Use(previous) })
	for _, trial := range []struct {
		count int
		want  string
	}{{1, "one item"}, {2, "pair {0}"}, {5, "many {0}"}} {
		// Replacement contents must remain literal, including braces.
		if got := NFormat("{0} item", "{0} items", trial.count, "{0}"); got != trial.want {
			t.Errorf("NFormat(%d) = %q, want %q", trial.count, got, trial.want)
		}
	}
}
