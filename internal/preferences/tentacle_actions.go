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
	"strconv"
	"strings"
	"time"
	"unsafe"

	"git.stormux.org/storm/cthulhu/internal/i18n"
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
	if page.snapshot == nil || page.snapshot.Suppressed || page.snapshot.Message != "" {
		message := "Tentacle management is unavailable for this run."
		if page.snapshot != nil && page.snapshot.Message != "" {
			message = page.snapshot.Message
		}
		return nil, errors.New(message)
	}
	if action == C.PREFS_TENTACLE_CHECK_UPDATES {
		return &tentacle.ManagementRequest{Action: "check-updates"}, nil
	}
	if action == C.PREFS_TENTACLE_AUTOMATIC_CHECKS {
		id := C.CString("tentacleAutomaticChecks")
		enabled := C.prefs_check_get(id) != 0
		C.free(unsafe.Pointer(id))
		if enabled {
			return &tentacle.ManagementRequest{Action: "automatic-checks-on"}, nil
		}
		return &tentacle.ManagementRequest{Action: "automatic-checks-off"}, nil
	}
	if action == C.PREFS_TENTACLE_UPDATE_ALL {
		return page.updateAll()
	}
	if action == C.PREFS_TENTACLE_INSTALL_FILE {
		return page.installFile()
	}
	if action == C.PREFS_TENTACLE_REPOSITORY_ADD {
		return page.addRepository()
	}
	if action == C.PREFS_TENTACLE_REPOSITORY_REMOVE {
		origin := page.origin()
		if origin == "" {
			return nil, errors.New("Select a repository tab first.")
		}
		return &tentacle.ManagementRequest{Action: "repository-remove", URL: origin}, nil
	}
	selected := page.selected()
	if selected == nil {
		return nil, errors.New("Select a tentacle first.")
	}
	page.selectedKey = selected.key
	if action == C.PREFS_TENTACLE_INSTALL && selected.installed {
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
		manifest, revision := findTentacleManifest(page.snapshot, update.RepositoryURL, update.RepositoryID, update.LocalID)
		if manifest == nil {
			return nil, errors.New(i18n.T("The update is no longer listed by its repository. Use Check for updates and try again."))
		}
		message := tentacleUpdateConfirmation(entry, update, *manifest)
		if !confirmTentaclePackage(message, "Update") {
			return nil, nil
		}
		request := &tentacle.ManagementRequest{Action: "upgrade", ID: update.LocalID, URL: update.RepositoryURL, ReviewedRevision: revision}
		if entry.Enabled {
			entry.Conflicts = manifest.Conflicts
			if !page.confirmConflicts(request, entry) {
				return nil, nil
			}
		}
		return request, nil
	}
	return nil, errors.New(i18n.T("This tentacle is up to date. Use Check for updates to look for a newer version."))
}

// updateAll reviews every repository update: one confirmation for the set,
// and another only for an update that needs new permissions or brings new
// conflicts. Packages installed from a file are left to the user.
func (page *tentaclePage) updateAll() (*tentacle.ManagementRequest, error) {
	type candidate struct {
		entry    tentacle.Entry
		update   tentacle.AvailableUpdate
		manifest tentacle.Manifest
		revision string
	}
	var candidates []candidate
	var lines []string
	for _, update := range page.snapshot.Updates {
		index := slices.IndexFunc(page.snapshot.Entries, func(status tentacle.EntryStatus) bool { return status.Entry.ID == update.ID })
		if index < 0 || page.snapshot.Entries[index].Entry.FromFile() {
			continue
		}
		manifest, revision := findTentacleManifest(page.snapshot, update.RepositoryURL, update.RepositoryID, update.LocalID)
		if manifest == nil {
			continue
		}
		candidates = append(candidates, candidate{entry: page.snapshot.Entries[index].Entry, update: update, manifest: *manifest, revision: revision})
		lines = append(lines, i18n.Format("{0}, version {1} to {2}", update.Name, update.InstalledVersion, update.AvailableVersion))
	}
	if len(candidates) == 0 {
		return nil, errors.New(i18n.T("No tentacle updates are available."))
	}
	message := i18n.NFormat("Update {0} tentacle?", "Update {0} tentacles?", len(candidates), strconv.Itoa(len(candidates))) + "\n\n" + strings.Join(lines, "\n") + "\n\n" +
		i18n.T("Only update packages from publishers you trust. Tentacles run with your account's access.")
	if !confirmTentacles(message, i18n.T("Update all"), i18n.T("Update all tentacles")) {
		return nil, nil
	}
	var requests []tentacle.ManagementRequest
	entries := page.installedEntries()
	for _, item := range candidates {
		capabilities, conflicts := tentacle.NewUpdatePermissions(item.entry, item.manifest)
		if (len(capabilities) != 0 || len(conflicts) != 0) && !confirmTentaclePackage(tentacleUpdateConfirmation(item.entry, item.update, item.manifest), "Update") {
			continue
		}
		request := tentacle.ManagementRequest{Action: "upgrade", ID: item.update.LocalID, URL: item.update.RepositoryURL, ReviewedRevision: item.revision}
		index := slices.IndexFunc(entries, func(entry tentacle.Entry) bool { return entry.ID == item.entry.ID })
		entry := entries[index]
		entry.Conflicts = item.manifest.Conflicts
		if entry.Enabled && !confirmTentacleConflicts(&request, entry, entries) {
			continue
		}
		entries[index] = entry
		for index := range entries {
			if slices.Contains(request.DisableConflicts, entries[index].ID) {
				entries[index].Enabled = false
			}
		}
		requests = append(requests, request)
	}
	if len(requests) == 0 {
		return nil, errors.New(i18n.T("No tentacle updates were selected."))
	}
	return &tentacle.ManagementRequest{Action: "upgrade-all", Upgrades: requests}, nil
}

func (page *tentaclePage) installPackage(selected *tentacleRow, action int) (*tentacle.ManagementRequest, error) {
	if action != C.PREFS_TENTACLE_TOGGLE && action != C.PREFS_TENTACLE_INSTALL {
		return nil, errors.New("Install this tentacle first.")
	}
	entry := selected.status.Entry
	manifest, revision := findTentacleManifest(page.snapshot, entry.Repository, entry.RepositoryID, entry.LocalID)
	if manifest == nil || len(manifest.Releases) == 0 {
		return nil, errors.New(i18n.T("No package has been published for this tentacle. Use Check for updates after a release is published."))
	}
	operation, label := "install", "Install"
	if action == C.PREFS_TENTACLE_TOGGLE {
		operation, label = "install-enable", "Install and enable"
	}
	message := tentacleInstallConfirmation(entry, *manifest, label)
	if !confirmTentaclePackage(message, label) {
		return nil, nil
	}
	request := &tentacle.ManagementRequest{Action: operation, ID: entry.LocalID, URL: entry.Repository, ReviewedRevision: revision}
	if operation == "install-enable" {
		entry.ID = tentacle.PackageID(tentacle.Repository{URL: entry.Repository, ID: entry.RepositoryID}, entry.LocalID)
		entry.Conflicts = manifest.Conflicts
		if !page.confirmConflicts(request, entry) {
			return nil, nil
		}
	}
	return request, nil
}

// addRepository asks for a repository URL. The dialog has closed before the
// request is sent. The typed text is kept until an add succeeds, so a
// mistake can be corrected when the dialog opens again.
func (page *tentaclePage) addRepository() (*tentacle.ManagementRequest, error) {
	texts := []string{i18n.T("Add repository"), i18n.T("Repository _URL"), i18n.T("Repository URL"), i18n.T("Add"), i18n.T("Cancel"), page.repositoryText}
	values := make([]*C.char, len(texts))
	for index, text := range texts {
		values[index] = C.CString(text)
	}
	chosen := C.prefs_tentacle_repository_url(values[0], values[1], values[2], values[3], values[4], values[5])
	for _, value := range values {
		C.free(unsafe.Pointer(value))
	}
	if chosen == nil {
		return nil, nil
	}
	page.repositoryText = C.GoString(chosen)
	C.g_free(C.gpointer(unsafe.Pointer(chosen)))
	origin, err := tentacle.RepositoryURL(page.repositoryText)
	if err != nil {
		return nil, err
	}
	return &tentacle.ManagementRequest{Action: "repository-add", URL: origin}, nil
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
	return confirmTentacles(message, label, label+" tentacle")
}

func confirmTentacles(message, label, title string) bool {
	text, button, heading := C.CString(message), C.CString(label), C.CString(title)
	defer C.free(unsafe.Pointer(text))
	defer C.free(unsafe.Pointer(button))
	defer C.free(unsafe.Pointer(heading))
	return C.prefs_tentacle_confirm(text, button, heading) != 0
}

// Snapshot repositories have unique identities and local package IDs.
func findTentacleManifest(snapshot *tentacle.Snapshot, origin, repositoryID, localID string) (*tentacle.Manifest, string) {
	for _, repository := range snapshot.Repositories {
		if repository.URL != origin || repository.ID != repositoryID {
			continue
		}
		for index := range repository.Tentacles {
			if repository.Tentacles[index].ID == localID {
				return &repository.Tentacles[index], repository.Revision
			}
		}
	}
	return nil, ""
}

// The registry owner checks the exact set again at commit time.
func (page *tentaclePage) installedEntries() []tentacle.Entry {
	entries := make([]tentacle.Entry, 0, len(page.snapshot.Entries))
	for _, status := range page.snapshot.Entries {
		entries = append(entries, status.Entry)
	}
	return entries
}

func (page *tentaclePage) confirmConflicts(request *tentacle.ManagementRequest, target tentacle.Entry) bool {
	return confirmTentacleConflicts(request, target, page.installedEntries())
}

func confirmTentacleConflicts(request *tentacle.ManagementRequest, target tentacle.Entry, entries []tentacle.Entry) bool {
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
