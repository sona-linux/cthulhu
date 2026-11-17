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
