// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package sound

import (
	"time"

	"git.stormux.org/storm/screenreader-common/tones"
)

func tone_wav(frequency float64, duration time.Duration, amplitude float64, ramp time.Duration) []byte {
	return tones.SineWAV(frequency, duration, amplitude, ramp)
}
