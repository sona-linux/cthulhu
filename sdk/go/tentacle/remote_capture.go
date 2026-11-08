// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import "git.stormux.org/storm/cthulhu/internal/tentaclewire"

type RemoteCapturedKey = tentaclewire.RemoteCapturedKey
type RemoteFocusRequest = tentaclewire.RemoteFocusRequest

const (
	RemoteFocusLocal  = tentaclewire.RemoteFocusLocal
	RemoteFocusRemote = tentaclewire.RemoteFocusRemote
)

func ValidRemoteCapturedKey(key RemoteCapturedKey) bool {
	return tentaclewire.ValidRemoteCapturedKey(key)
}

func ValidRemoteFocusRequest(request RemoteFocusRequest) bool {
	return tentaclewire.ValidRemoteFocusRequest(request)
}
