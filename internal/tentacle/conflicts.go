// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import (
	"errors"
	"slices"
)

// Conflicts name manifest IDs, independent of the package's installation
// source. Either side may declare a conflict, including with older packages.
func (entry Entry) conflictID() string {
	if entry.LocalID != "" {
		return entry.LocalID
	}
	return entry.ID
}

func validateConflicts(id string, conflicts []string) error {
	if len(conflicts) > DefaultLimits().Processes {
		return ErrLimit
	}
	seen := make(map[string]bool)
	for _, conflict := range conflicts {
		if !metadataId(conflict) || conflict == id || seen[conflict] {
			return errors.New("invalid or duplicate tentacle conflict")
		}
		seen[conflict] = true
	}
	return nil
}

func EntriesConflict(first, second Entry) bool {
	return first.ID != second.ID && (slices.Contains(first.Conflicts, second.conflictID()) ||
		slices.Contains(second.Conflicts, first.conflictID()))
}

// EnabledConflicts returns installed IDs in a stable order for confirmation.
func EnabledConflicts(entries []Entry, target Entry) []string {
	var result []string
	for _, entry := range entries {
		if entry.Enabled && EntriesConflict(target, entry) {
			result = append(result, entry.ID)
		}
	}
	slices.Sort(result)
	return result
}
