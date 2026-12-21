// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package preferences

import (
	"strings"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

func TestTentacleUpdateConfirmationDescribesPermissionChanges(t *testing.T) {
	entry := tentacle.Entry{Presentation: true}
	update := tentacle.AvailableUpdate{Name: "Example", InstalledVersion: "1.0", AvailableVersion: "1.1"}
	manifest := tentacle.Manifest{Capabilities: []string{"presentation", "interaction", "reader-settings"}, Conflicts: []string{"other"}}
	message := tentacleUpdateConfirmation(entry, update, manifest)
	for _, want := range []string{
		"Update Example from version 1.0 to version 1.1?",
		"Current capabilities: presentation.",
		"Repository declares: presentation, interaction, reader-settings.",
		"read the focused item and clipboard when invoked",
		"New conflicts declared by this update: other.",
		"Changes take effect immediately.",
	} {
		if !strings.Contains(message, want) {
			t.Fatalf("confirmation missing %q: %s", want, message)
		}
	}
	message = tentacleUpdateConfirmation(tentacle.Entry{}, update, tentacle.Manifest{})
	if !strings.Contains(message, "Current capabilities: none. Repository declares: none.") {
		t.Fatalf("empty capability sets were not described: %s", message)
	}
}

func TestTentacleInstallConfirmationDescribesInteractionAndSettings(t *testing.T) {
	entry := tentacle.Entry{Name: "Example", Version: "1.1", Repository: "https://example.org/tentacles"}
	manifest := tentacle.Manifest{Capabilities: []string{"presentation", "interaction", "reader-settings"}}
	message := tentacleInstallConfirmation(entry, manifest, "Install and enable")
	for _, want := range []string{
		"Install and enable Example version 1.1 from https://example.org/tentacles?",
		"read the focused item and clipboard when invoked",
		"temporarily change the reader voice configuration",
		"resource limits do not protect your files or network",
	} {
		if !strings.Contains(message, want) {
			t.Fatalf("confirmation missing %q: %s", want, message)
		}
	}
	message = tentacleInstallConfirmation(entry, tentacle.Manifest{}, "Install")
	if !strings.Contains(message, "This tentacle can register reader commands.") || strings.Contains(message, "write clipboard text") {
		t.Fatalf("command-only installation described incorrectly: %s", message)
	}
}

func TestRemoteGrantConfirmationExplainsDirectionAndConsent(t *testing.T) {
	entry := tentacle.Entry{RemoteGrants: []string{"output-observe"}}
	manifest := tentacle.Manifest{Capabilities: []string{"output-observe", "keyboard-inject", "remote-present", "keyboard-capture", "braille-stream", "clipboard-exchange"}}
	for _, message := range []string{tentacleInstallConfirmation(entry, manifest, "Install"), tentacleUpdateConfirmation(entry, tentacle.AvailableUpdate{}, manifest)} {
		for _, want := range []string{"share local reader output", "type and press keys on this computer", "capture local keyboard input", "present output received", "Each session requires local approval", "receive text with session permission", "Installation does not start a connection"} {
			if !strings.Contains(message, want) {
				t.Fatalf("missing %q in %s", want, message)
			}
		}
	}
	if !strings.Contains(tentacleUpdateCapabilities(entry, manifest, "Repository"), "Current capabilities: output-observe.") {
		t.Fatal("existing grants hidden")
	}
}

func TestAutomationPermissionIsDisclosedSeparately(t *testing.T) {
	for _, granted := range []bool{false, true} {
		manifest := tentacle.Manifest{Capabilities: []string{"presentation", "interaction"}}
		if granted {
			manifest.Capabilities = append(manifest.Capabilities, "automation")
		}
		for _, message := range []string{tentacleInstallConfirmation(tentacle.Entry{}, manifest, "Install"), tentacleUpdateConfirmation(tentacle.Entry{}, tentacle.AvailableUpdate{}, manifest)} {
			if strings.Contains(message, "control the mouse and OCR") != granted {
				t.Fatal("automation permission described incorrectly", message)
			}
		}
	}
}

func TestTentacleFileConfirmationNamesSourceDigestAndReplacement(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	file := tentacle.PackageFile{Manifest: tentacle.Manifest{ID: "echo", Name: "Echo", Version: "0.2", Capabilities: []string{"presentation", "interaction"}}, SHA256: digest}
	message := tentacleFileConfirmation(file, "/home/Username/Downloads/echo-0.2-linux-amd64.tar.gz", nil)
	for _, want := range []string{"Install and enable Echo version 0.2 from the file echo-0.2-linux-amd64.tar.gz?", "open internal forms", "comes from a file, not a repository", "install a newer package file", "Only install packages from publishers you trust", "Package SHA-256: " + digest} {
		if !strings.Contains(message, want) {
			t.Fatalf("file confirmation lacks %q: %s", want, message)
		}
	}
	if strings.Contains(message, "/home/Username") {
		t.Fatal("confirmation shows the full path", message)
	}
	previous := tentacle.Entry{Name: "Echo", Version: "0.1", Presentation: true}
	message = tentacleFileConfirmation(file, "/tmp/echo.tgz", &previous)
	for _, want := range []string{"Replace Echo version 0.1 with version 0.2 from the file echo.tgz?", "Current capabilities: presentation. Package file declares: presentation, interaction."} {
		if !strings.Contains(message, want) {
			t.Fatalf("replacement confirmation lacks %q: %s", want, message)
		}
	}
}

func TestFileInstallTargetAllowsOneSource(t *testing.T) {
	fromFile := tentacle.Entry{ID: tentacle.FilePackageID("echo"), LocalID: "echo", Name: "Echo", PackageDirectory: "/packages/package-1"}
	fromRepository := tentacle.Entry{ID: "pkg-repository", LocalID: "echo", Name: "Echo", Repository: "https://example.org/team/tentacles", RepositoryID: "example.tentacles", PackageDirectory: "/packages/package-2"}
	snapshot := &tentacle.Snapshot{Entries: []tentacle.EntryStatus{{Entry: fromFile}}}
	if previous, err := fileInstallTarget(snapshot, "echo"); err != nil || previous == nil || previous.ID != fromFile.ID {
		t.Fatal("file copy not replaced", previous, err)
	}
	if previous, err := fileInstallTarget(snapshot, "other"); err != nil || previous != nil {
		t.Fatal("new tentacle treated as a replacement", previous, err)
	}
	snapshot.Entries = []tentacle.EntryStatus{{Entry: fromRepository}}
	if _, err := fileInstallTarget(snapshot, "echo"); err == nil || !strings.Contains(err.Error(), "Remove that copy") {
		t.Fatal("file copy allowed beside a repository copy", err)
	}
}
