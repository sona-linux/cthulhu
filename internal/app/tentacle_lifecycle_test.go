// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

func TestRemoveRetiredPackagesReportsPersistentFailureOnce(t *testing.T) {
	directory := t.TempDir()
	registryPath := filepath.Join(directory, "registry.json")
	root := tentacle.PackageRoot(registryPath)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	// A regular file where a package directory is expected fails removal
	// on every attempt.
	packageDirectory := filepath.Join(root, "package-stuck")
	if err := os.WriteFile(packageDirectory, []byte("stuck"), 0o644); err != nil {
		t.Fatal(err)
	}
	runtime := &tentacleRuntime{
		logger:        slog.New(slog.DiscardHandler),
		registry:      &tentacle.Registry{Path: registryPath},
		announcements: make(chan string, 4),
	}
	entry := tentacle.Entry{ID: "stuck", PackageDirectory: packageDirectory}
	owner := &tentacleLifecycle{
		runtime:         runtime,
		removedPackages: map[string]tentacleRetiredPackage{packageDirectory: {entry: entry}},
	}
	for range 3 {
		owner.removeRetiredPackages()
	}
	if _, retained := owner.removedPackages[packageDirectory]; !retained {
		t.Fatal("failed removal was not retained for retry")
	}
	reports := 0
	for {
		select {
		case <-runtime.announcements:
			reports++
		default:
			if reports != 1 {
				t.Fatalf("persistent failure reported %d times, want 1", reports)
			}
			return
		}
	}
}
