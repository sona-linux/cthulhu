// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import "strings"

// splitKeyBinding reads AT-SPI's "mnemonic;full sequence;accelerator". An
// empty mnemonic must not turn an unrelated accelerator into a fabricated one.
func splitKeyBinding(binding string) (mnemonic, accelerator string) {
	fields := strings.SplitN(binding, ";", 3)
	mnemonic = sanitizeSnapshotField(fields[0])
	if len(fields) == 3 {
		accelerator = sanitizeSnapshotField(fields[2])
	}
	return mnemonic, accelerator
}
