// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package preferences

/*
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unsafe"

	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

func (page *tentaclePage) action(action int) (*tentacle.ManagementRequest, error) {
	if action == C.PREFS_TENTACLE_SELECT {
		if selected := page.selected(); selected != nil {
			page.selectedKey = selected.key
		}
		page.controls()
		return nil, nil
	}
	if action == C.PREFS_TENTACLE_REPOSITORY_SELECT {
		page.render()
		return nil, nil
	}
	if action == C.PREFS_TENTACLE_REFRESH {
		return &tentacle.ManagementRequest{Action: "list"}, nil
	}
	if page.snapshot == nil || page.snapshot.Suppressed || page.snapshot.Message != "" {
		message := "Tentacle management is unavailable for this run."
		if page.snapshot != nil && page.snapshot.Message != "" {
			message = page.snapshot.Message
		}
		return nil, errors.New(message)
	}
	if action == C.PREFS_TENTACLE_INSTALL_FILE {
		return page.installFile()
	}
	if action == C.PREFS_TENTACLE_REPOSITORY_ADD {
		id := C.CString("tentacleRepositoryURL")
		origin, err := tentacle.RepositoryURL(C.GoString(C.prefs_entry_get(id)))
		C.free(unsafe.Pointer(id))
		if err != nil {
			return nil, err
		}
		return &tentacle.ManagementRequest{Action: "repository-add", URL: origin}, nil
	}
	if action == C.PREFS_TENTACLE_REPOSITORY_REMOVE || action == C.PREFS_TENTACLE_REPOSITORY_REFRESH {
		origin := page.origin()
		if origin == "" {
			return nil, errors.New("Select a repository tab first.")
		}
		operation := "repository-remove"
		if action == C.PREFS_TENTACLE_REPOSITORY_REFRESH {
			operation = "repository-refresh"
		}
		return &tentacle.ManagementRequest{Action: operation, URL: origin}, nil
	}
	selected := page.selected()
	if selected == nil {
		return nil, errors.New("Select a tentacle first.")
	}
	page.selectedKey = selected.key
	if action == C.PREFS_TENTACLE_UPDATE {
		return page.updatePackage(selected)
	}
	if !selected.installed {
		return page.installPackage(selected, action)
	}
	operation := ""
	switch action {
	case C.PREFS_TENTACLE_TOGGLE:
		operation = "enable"
		if selected.status.Entry.Enabled {
			operation = "disable"
		}
	case C.PREFS_TENTACLE_RETRY:
		operation = "retry"
	case C.PREFS_TENTACLE_REMOVE:
		operation = "remove"
	case C.PREFS_TENTACLE_SETTINGS:
		operation = "settings"
	default:
		return nil, errors.New("Unknown tentacle action.")
	}
	request := &tentacle.ManagementRequest{Action: operation, ID: selected.status.Entry.ID}
	if operation == "enable" {
		if !page.confirmConflicts(request, selected.status.Entry) {
			return nil, nil
		}
	}
	return request, nil
}

func (page *tentaclePage) updatePackage(selected *tentacleRow) (*tentacle.ManagementRequest, error) {
	if !selected.installed {
		return nil, errors.New("Install this tentacle first.")
	}
	entry := selected.status.Entry
	if entry.FromFile() {
		return nil, errors.New("This tentacle was installed from a file. To update it, use Install from file with the newer package.")
	}
	for _, update := range page.snapshot.Updates {
		if update.ID != entry.ID {
			continue
		}
		manifest := findTentacleManifest(page.snapshot, update.RepositoryURL, update.RepositoryID, update.LocalID)
		if manifest == nil {
			return nil, errors.New("Updated package manifest is unavailable; refresh the repository before upgrading.")
		}
		message := tentacleUpdateConfirmation(entry, update, *manifest)
		if !confirmTentaclePackage(message, "Update") {
			return nil, nil
		}
		request := &tentacle.ManagementRequest{Action: "upgrade", ID: update.LocalID, URL: update.RepositoryURL}
		if entry.Enabled {
			entry.Conflicts = manifest.Conflicts
			if !page.confirmConflicts(request, entry) {
				return nil, nil
			}
		}
		return request, nil
	}
	return nil, errors.New("No newer version is available for the selected tentacle. Refresh its repository to check again.")
}

func (page *tentaclePage) installPackage(selected *tentacleRow, action int) (*tentacle.ManagementRequest, error) {
	if action != C.PREFS_TENTACLE_TOGGLE && action != C.PREFS_TENTACLE_INSTALL {
		return nil, errors.New("Install this tentacle first.")
	}
	entry := selected.status.Entry
	manifest := findTentacleManifest(page.snapshot, entry.Repository, entry.RepositoryID, entry.LocalID)
	if manifest == nil || len(manifest.Releases) == 0 {
		return nil, errors.New("No package has been published for this tentacle. Refresh the repository after a release is published.")
	}
	operation, label := "install", "Install"
	if action == C.PREFS_TENTACLE_TOGGLE {
		operation, label = "install-enable", "Install and enable"
	}
	message := tentacleInstallConfirmation(entry, *manifest, label)
	if !confirmTentaclePackage(message, label) {
		return nil, nil
	}
	request := &tentacle.ManagementRequest{Action: operation, ID: entry.LocalID, URL: entry.Repository}
	if operation == "install-enable" {
		entry.ID = tentacle.PackageID(tentacle.Repository{URL: entry.Repository, ID: entry.RepositoryID}, entry.LocalID)
		entry.Conflicts = manifest.Conflicts
		if !page.confirmConflicts(request, entry) {
			return nil, nil
		}
	}
	return request, nil
}

// installFile reviews a package file chosen on this computer. The request
// carries the reviewed digest, and the reader installs only those bytes.
func (page *tentaclePage) installFile() (*tentacle.ManagementRequest, error) {
	chosen := C.prefs_tentacle_choose_file()
	if chosen == nil {
		return nil, nil
	}
	filename := C.GoString(chosen)
	C.g_free(C.gpointer(unsafe.Pointer(chosen)))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	file, err := tentacle.InspectPackageFile(ctx, filename)
	if err != nil {
		return nil, fmt.Errorf("The package file cannot be installed: %w", err)
	}
	previous, err := fileInstallTarget(page.snapshot, file.Manifest.ID)
	if err != nil {
		return nil, err
	}
	operation, label := "file-install-enable", "Install and enable"
	if previous != nil {
		operation, label = "file-install", "Replace"
	}
	if !confirmTentaclePackage(tentacleFileConfirmation(file, filename, previous), label) {
		return nil, nil
	}
	page.selectedKey = "\x00\x00" + file.Manifest.ID
	request := &tentacle.ManagementRequest{Action: operation, ID: file.Manifest.ID, Path: filename, SHA256: file.SHA256}
	if previous == nil || previous.Enabled {
		target := tentacle.Entry{ID: tentacle.FilePackageID(file.Manifest.ID), LocalID: file.Manifest.ID, Name: file.Manifest.Name, Conflicts: file.Manifest.Conflicts}
		if !page.confirmConflicts(request, target) {
			return nil, nil
		}
	}
	return request, nil
}

// fileInstallTarget returns the copy a package file replaces, if any. A copy
// installed from a repository must be removed first, so the two never share
// key bindings or settings.
func fileInstallTarget(snapshot *tentacle.Snapshot, localID string) (*tentacle.Entry, error) {
	for _, status := range snapshot.Entries {
		entry := status.Entry
		if entry.LocalID != localID {
			continue
		}
		if !entry.FromFile() {
			name := entry.Name
			if name == "" {
				name = localID
			}
			return nil, fmt.Errorf("%s is already installed from %s. Remove that copy before installing it from a file.", name, tentacle.RepositoryLabel(entry.Repository))
		}
		return &entry, nil
	}
	return nil, nil
}

func confirmTentaclePackage(message, label string) bool {
	text, button := C.CString(message), C.CString(label)
	defer C.free(unsafe.Pointer(text))
	defer C.free(unsafe.Pointer(button))
	return C.prefs_tentacle_confirm(text, button) != 0
}

// Snapshot repositories have unique identities and local package IDs.
func findTentacleManifest(snapshot *tentacle.Snapshot, origin, repositoryID, localID string) *tentacle.Manifest {
	for _, repository := range snapshot.Repositories {
		if repository.URL != origin || repository.ID != repositoryID {
			continue
		}
		for index := range repository.Tentacles {
			if repository.Tentacles[index].ID == localID {
				return &repository.Tentacles[index]
			}
		}
	}
	return nil
}

// The registry owner checks the exact set again at commit time.
func (page *tentaclePage) confirmConflicts(request *tentacle.ManagementRequest, target tentacle.Entry) bool {
	entries := make([]tentacle.Entry, 0, len(page.snapshot.Entries))
	for _, status := range page.snapshot.Entries {
		entries = append(entries, status.Entry)
	}
	conflicts := tentacle.EnabledConflicts(entries, target)
	if len(conflicts) == 0 {
		return true
	}
	var names []string
	for _, entry := range entries {
		if slices.Contains(conflicts, entry.ID) {
			name := entry.Name
			if name == "" {
				name = entry.ID
			}
			names = append(names, name)
		}
	}
	name := target.Name
	if name == "" {
		name = target.ID
	}
	message := fmt.Sprintf("%s conflicts with the enabled tentacles %s. Disable them and continue?", name, strings.Join(names, ", "))
	if !confirmTentaclePackage(message, "Disable and continue") {
		return false
	}
	request.DisableConflicts = conflicts
	return true
}
