// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import (
	"slices"
	"testing"
)

func TestConflictsUseManifestIdentityAcrossInstallationSources(t *testing.T) {
	first := Entry{ID: "package-one", LocalID: "claude", Enabled: true}
	second := Entry{ID: "package-two", LocalID: "codex", Conflicts: []string{"claude"}, Enabled: true}
	if !EntriesConflict(first, second) || !EntriesConflict(second, first) {
		t.Fatal("one-sided declaration did not work in both directions")
	}
	if got := EnabledConflicts([]Entry{first, second}, second); !slices.Equal(got, []string{first.ID}) {
		t.Fatalf("wrong conflict IDs: %v", got)
	}
	first.Enabled = false
	if got := EnabledConflicts([]Entry{first, second}, second); len(got) != 0 {
		t.Fatalf("disabled tentacle was a conflict: %v", got)
	}
	for _, invalid := range [][]string{{"codex"}, {"claude", "claude"}, {"Invalid ID"}} {
		if validateConflicts("codex", invalid) == nil {
			t.Fatalf("accepted invalid declaration %v", invalid)
		}
	}
}
