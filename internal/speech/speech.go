// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package speech

import sd "git.stormux.org/storm/screenreader-common/speechdispatcher"

type Client = sd.Client
type Settings = sd.Settings
type Fragment = sd.Fragment
type Voice = sd.Voice
type Catalog = sd.Catalog

var DefaultSocketAddress = sd.DefaultSocketAddress
var Discover = sd.Discover
var ReadDefaults = sd.ReadDefaults

// ErrRetuneNeedsReconnect reports settings that only a fresh connection can apply.
var ErrRetuneNeedsReconnect = sd.ErrRetuneNeedsReconnect

func New(socket string) *Client { return NewWithSettings(socket, Settings{}) }
func NewWithSettings(socket string, settings Settings) *Client {
	settings.ClientName = "cthulhu"
	return sd.NewWithSettings(socket, settings)
}
