// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"git.stormux.org/storm/cthulhu/internal/version"
	"git.stormux.org/storm/cthulhu/internal/wine"
)

func presentVersion(speech speechEnqueuer, atspiVersion, sessionType, sessionDesktop string) {
	speech.Enqueue(speechRequest{
		Text:  version.Details(atspiVersion, sessionType, sessionDesktop, wine.InstalledVersion()),
		Role:  "system",
		Cause: "version",
	})
}
