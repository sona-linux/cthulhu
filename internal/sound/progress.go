// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package sound

import (
	"math"
	"strconv"
	"strings"

	"git.stormux.org/storm/screenreader-common/tones"
)

const progressCuePrefix = "generated-progress-tone:"

func ProgressCueName(percentage float64) string {
	return progressCuePrefix + strconv.FormatFloat(percentage, 'g', -1, 64)
}

func progress_percentage(cue string) (float64, bool) {
	if !strings.HasPrefix(cue, progressCuePrefix) {
		return 0, false
	}
	percentage, err := strconv.ParseFloat(strings.TrimPrefix(cue, progressCuePrefix), 64)
	return percentage, err == nil && !math.IsNaN(percentage) && !math.IsInf(percentage, 0) && percentage >= 0 && percentage <= 100
}

func progress_tone_wav(percentage float64) []byte       { return tones.ProgressWAV(percentage) }
func nvda_tone_wav(hz float64, milliseconds int) []byte { return tones.NVDAWAV(hz, milliseconds) }
