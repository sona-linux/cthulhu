// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package app

// Application metadata is independent of the mouse/OCR automation permission.
type tentacleApplication interface {
	ApplicationWindow(string) (uint64, error)
}
