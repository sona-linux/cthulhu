// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package preferences

/*
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"reflect"
	"slices"
	"strings"
	"unsafe"

	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

type tentacleRow struct {
	key       string
	status    tentacle.EntryStatus
	installed bool
	cells     []string // Last rendered cell text.
}

type tentaclePage struct {
	snapshot    *tentacle.Snapshot
	rows        []tentacleRow
	origins     []string
	selectedKey string
	// repositoryText is the last URL typed in the Add repository dialog.
	repositoryText       string
	lastRepositoryNotice string
}

func tentacleRows(snapshot *tentacle.Snapshot, origin string) []tentacleRow {
	if snapshot == nil {
		return nil
	}
	var rows []tentacleRow
	seen := make(map[string]bool)
	repositoryIDs := make(map[string]string)
	for _, repository := range snapshot.Repositories {
		repositoryIDs[repository.URL] = repository.ID
	}
	for _, status := range snapshot.Entries {
		entry := status.Entry
		localID := entry.LocalID
		if localID == "" {
			localID = entry.ID
		}
		key := entry.Repository + "\x00" + entry.RepositoryID + "\x00" + localID
		seen[key] = true
		if origin == "" || entry.Repository == origin && entry.RepositoryID == repositoryIDs[origin] {
			rows = append(rows, tentacleRow{key: key, status: status, installed: true})
		}
	}
	for _, repository := range snapshot.Repositories {
		if origin != "" && repository.URL != origin {
			continue
		}
		for _, manifest := range repository.Tentacles {
			key := repository.URL + "\x00" + repository.ID + "\x00" + manifest.ID
			if seen[key] {
				continue
			}
			status := tentacle.EntryStatus{
				Entry:   tentacle.Entry{ID: manifest.ID, LocalID: manifest.ID, Name: manifest.Name, Version: manifest.Version, Conflicts: manifest.Conflicts, Repository: repository.URL, RepositoryID: repository.ID},
				State:   "Available",
				Message: manifest.Description,
			}
			rows = append(rows, tentacleRow{key: key, status: status})
		}
	}
	return rows
}

func (page *tentaclePage) selected() *tentacleRow {
	row := int(C.prefs_tentacle_selected())
	if row < 0 || row >= len(page.rows) {
		return nil
	}
	return &page.rows[row]
}

func (page *tentaclePage) origin() string {
	index := int(C.prefs_tentacle_repository_selected()) - 1
	if index < 0 || index >= len(page.origins) {
		return ""
	}
	return page.origins[index]
}

// update returns the repository update for an installed row, if any.
func (page *tentaclePage) update(row *tentacleRow) *tentacle.AvailableUpdate {
	if page.snapshot == nil || row == nil || !row.installed {
		return nil
	}
	for index := range page.snapshot.Updates {
		if page.snapshot.Updates[index].ID == row.status.Entry.ID {
			return &page.snapshot.Updates[index]
		}
	}
	return nil
}

func (page *tentaclePage) controls() {
	selected := page.selected()
	installed, failed := false, false
	label, installable := i18n.T("Install"), false
	if selected != nil {
		installed, failed = selected.installed, selected.installed && selected.status.Entry.Enabled && selected.status.State == "failed"
		installable = !installed
		if update := page.update(selected); update != nil {
			label, installable = i18n.Format("Update to {0}", update.AvailableVersion), true
		} else if installed {
			label = i18n.T("Update")
		}
	}
	available := page.snapshot != nil && !page.snapshot.Suppressed && page.snapshot.Message == ""
	updates, automatic := false, false
	if page.snapshot != nil {
		updates, automatic = len(page.snapshot.Updates) != 0, page.snapshot.AutomaticChecks
	}
	text := C.CString(label)
	defer C.free(unsafe.Pointer(text))
	C.prefs_tentacle_controls(boolean(available), boolean(installed), boolean(failed), boolean(page.origin() != ""), text, boolean(installable), boolean(updates), boolean(automatic))
}

// rowTexts gives the table cells of a row.
func (page *tentaclePage) rowTexts(row tentacleRow) []string {
	entry := row.status.Entry
	name := entry.Name
	if name == "" {
		name = entry.ID
	}
	repository := tentacle.RepositoryLabel(entry.Repository)
	if entry.FromFile() {
		repository = "Installed from file"
	} else if entry.Repository == "" {
		repository = "Local development"
	}
	state, version := row.status.State, entry.Version
	if update := page.update(&row); update != nil {
		state = i18n.Format("{0}, update available", state)
		version = i18n.Format("{0}, update {1} available", entry.Version, update.AvailableVersion)
	}
	return []string{name, state, version, repository, row.status.Message, strings.Join(row.status.Shortcuts, "; ")}
}

// render rebuilds the table only when its rows change. A status change
// updates the rows in place, so the cursor and selection stay put.
func (page *tentaclePage) render() {
	rows := tentacleRows(page.snapshot, page.origin())
	same := len(rows) == len(page.rows) && int(C.prefs_tentacle_rows()) == len(rows)
	for index := 0; same && index < len(rows); index++ {
		same = rows[index].key == page.rows[index].key
	}
	previous := page.rows
	page.rows = rows
	if !same {
		C.prefs_tentacles_clear()
	}
	selectedRow := -1
	for index, row := range page.rows {
		values := page.rowTexts(row)
		page.rows[index].cells = values
		if same && slices.Equal(previous[index].cells, values) && previous[index].status.Entry.Enabled == row.status.Entry.Enabled {
			continue
		}
		texts := make([]*C.char, len(values))
		for item, value := range values {
			texts[item] = C.CString(value)
		}
		if same {
			C.prefs_tentacle_set_row(C.int(index), boolean(row.status.Entry.Enabled), texts[0], texts[1], texts[2], texts[3], texts[4], texts[5])
		} else {
			C.prefs_tentacle_append(boolean(row.status.Entry.Enabled), texts[0], texts[1], texts[2], texts[3], texts[4], texts[5])
		}
		for _, text := range texts {
			C.free(unsafe.Pointer(text))
		}
		if row.key == page.selectedKey {
			selectedRow = index
		}
	}
	if !same {
		C.prefs_tentacle_select(C.int(selectedRow))
	}
	page.controls()
}

// repositoryLabels names repository tabs, marking a failed update check.
func repositoryLabels(snapshot *tentacle.Snapshot, origins []string) []string {
	counts := make(map[string]int)
	for _, value := range origins {
		counts[tentacle.RepositoryLabel(value)]++
	}
	labels := make([]string, len(origins))
	for index, value := range origins {
		label := tentacle.RepositoryLabel(value)
		if counts[label] > 1 {
			label = value
		}
		if snapshot != nil && snapshot.RepositoryErrors[value] != "" {
			label = i18n.Format("{0} (update check failed)", label)
		}
		labels[index] = label
	}
	return labels
}

// repositoryNotice explains a failed update check of the selected repository.
func (page *tentaclePage) repositoryNotice() string {
	origin := page.origin()
	if page.snapshot == nil || origin == "" || page.snapshot.RepositoryErrors[origin] == "" {
		return ""
	}
	return i18n.Format("The last update check of this repository failed: {0}", page.snapshot.RepositoryErrors[origin])
}

// Show the selected repository's failure without replacing unrelated status
// messages when a healthy tab is selected.
func (page *tentaclePage) showRepositoryNotice() {
	notice := page.repositoryNotice()
	if notice == page.lastRepositoryNotice {
		return
	}
	if notice != "" {
		status(notice, false)
	} else if page.lastRepositoryNotice != "" {
		id := C.CString("status")
		current := C.GoString(C.prefs_entry_get(id))
		C.free(unsafe.Pointer(id))
		if current == page.lastRepositoryNotice {
			status("", false)
		}
	}
	page.lastRepositoryNotice = notice
}

func (page *tentaclePage) populate(snapshot *tentacle.Snapshot) {
	if selected := page.selected(); selected != nil {
		page.selectedKey = selected.key
	}
	origin := page.origin()
	var origins []string
	if snapshot != nil {
		for _, repository := range snapshot.Repositories {
			origins = append(origins, repository.URL)
		}
	}
	labels := repositoryLabels(snapshot, origins)
	if !reflect.DeepEqual(page.origins, origins) {
		C.prefs_tentacle_repositories_clear()
		selectedPage := 0
		for index, value := range origins {
			text := C.CString(labels[index])
			C.prefs_tentacle_repository_append(text)
			C.free(unsafe.Pointer(text))
			if value == origin {
				selectedPage = index + 1
			}
		}
		page.origins = origins
		C.prefs_tentacle_repository_select(C.int(selectedPage))
	} else {
		for index, label := range labels {
			text := C.CString(label)
			C.prefs_tentacle_repository_label(C.int(index+1), text)
			C.free(unsafe.Pointer(text))
		}
	}
	page.snapshot = snapshot
	page.render()
}

func (page *tentaclePage) accepted(request *tentacle.ManagementRequest) {
	if request.Action == "repository-add" {
		page.repositoryText = ""
	}
	page.controls()
}
