// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

// Package i18n is Cthulhu's setup of the shared gettext loader: the
// "cthulhu" domain, installed catalogs under /usr/share/locale and catalogs
// bundled from locale/. Application text, accessible names and other
// external content must never pass through this package; only Cthulhu's own
// user-facing messages do. See TRANSLATIONS.md in screenreader-common.
package i18n

import (
	"embed"
	"io/fs"

	common "git.stormux.org/storm/screenreader-common/i18n"
)

const Domain = "cthulhu"
const LocaleDir = common.LocaleDir

// locale holds cthulhu.pot and, once contributed, <lang>/LC_MESSAGES/cthulhu.po.
//
//go:embed locale
var bundled embed.FS

type Catalog = common.Catalog

var active common.Active

// Language follows Python gettext's environment precedence.
func Language() string { return common.Language() }

// New loads Cthulhu's installed catalogs under root, then its bundled ones.
func New(root, languages string) *Catalog {
	return common.New(Domain, root, languages, fs.FS(bundled), "locale")
}

// Use installs an immutable catalog and returns the previous one. Configure
// once at startup; no catalog loading belongs on the input/event path.
func Use(catalog *Catalog) *Catalog { return active.Use(catalog) }

func T(message string) string { return active.T(message) }

func N(singular, plural string, count int) string { return active.N(singular, plural, count) }

// NFormat chooses the plural form for count, then substitutes positional
// fields as Format does.
func NFormat(singular, plural string, count int, fields ...string) string {
	return active.NFormat(singular, plural, count, fields...)
}

// Format substitutes positional fields {0}, {1}, ... after lookup, so
// translators can reorder them.
func Format(message string, fields ...string) string { return active.Format(message, fields...) }
