// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import "git.stormux.org/storm/cthulhu/internal/version"

func presentVersion(speech speechEnqueuer, atspiVersion, sessionType, sessionDesktop string) {
	speech.Interrupt()
	speech.Enqueue(speechRequest{
		Text:  version.Details(atspiVersion, sessionType, sessionDesktop),
		Role:  "system",
		Cause: "version",
	})
}
