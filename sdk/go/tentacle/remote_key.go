// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import "git.stormux.org/storm/cthulhu/internal/tentaclewire"

type RemoteKey = tentaclewire.RemoteKey
type RemoteKeyRequest = tentaclewire.RemoteKeyRequest

func ValidRemoteKey(key RemoteKey) bool { return tentaclewire.ValidRemoteKey(key) }

func ValidRemoteKeyRequest(request RemoteKeyRequest) bool {
	return tentaclewire.ValidRemoteKeyRequest(request)
}
