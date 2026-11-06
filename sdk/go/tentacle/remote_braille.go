// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import "git.stormux.org/storm/cthulhu/internal/tentaclewire"

type RemoteBraille = tentaclewire.RemoteBraille
type RemoteBrailleRequest = tentaclewire.RemoteBrailleRequest

func ValidRemoteBraille(value RemoteBraille) bool { return tentaclewire.ValidRemoteBraille(value) }

func ValidRemoteBrailleRequest(request RemoteBrailleRequest) bool {
	return tentaclewire.ValidRemoteBrailleRequest(request)
}
