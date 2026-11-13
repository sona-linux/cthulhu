// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package speech

import sd "git.stormux.org/storm/screenreader-common/speechdispatcher"

func LocaleVoices(voices []Voice) []Voice { return sd.LanguageVoices(voices, "") }
