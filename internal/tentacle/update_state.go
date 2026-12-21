// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// Update checks run this long after the reader starts, so their announcement
// never competes with startup speech, and then this often.
const (
	UpdateCheckStartDelay = 2 * time.Minute
	UpdateCheckInterval   = 24 * time.Hour
	// Opening preferences checks again only when the last check is older.
	UpdateCheckStaleAfter = time.Hour
)

const maxUpdateStateBytes = 256 * 1024

// UpdateState is kept apart from tentacles.toml: that file is decoded
// strictly, so new fields there would stop older readers from loading it.
type UpdateState struct {
	AutomaticChecks bool
	LastCheck       time.Time
	// Announced maps an installed tentacle ID to the newest version already
	// announced for it, so each version is announced once.
	Announced map[string]string
}

type updateStateDocument struct {
	Version         int               `toml:"version"`
	AutomaticChecks *bool             `toml:"automatic-checks,omitempty"`
	LastCheck       time.Time         `toml:"last-check,omitempty"`
	Announced       map[string]string `toml:"announced,omitempty"`
}

// DefaultUpdateState checks automatically and has announced nothing.
func DefaultUpdateState() UpdateState {
	return UpdateState{AutomaticChecks: true, Announced: map[string]string{}}
}

func UpdateStatePath(registryPath string) string {
	return filepath.Join(filepath.Dir(registryPath), "tentacle-updates.toml")
}

// LoadUpdateState never fails: a missing, unreadable or damaged file gives
// the defaults. The state only controls when to check and what to announce.
func LoadUpdateState(path string) UpdateState {
	state := DefaultUpdateState()
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return state
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return state
	}
	data, err := io.ReadAll(io.LimitReader(file, maxUpdateStateBytes+1))
	if err != nil || len(data) > maxUpdateStateBytes {
		return state
	}
	var document updateStateDocument
	if err := toml.Unmarshal(data, &document); err != nil || document.Version != 1 {
		return state
	}
	if document.AutomaticChecks != nil {
		state.AutomaticChecks = *document.AutomaticChecks
	}
	state.LastCheck = document.LastCheck
	for id, version := range document.Announced {
		if id != "" && version != "" {
			state.Announced[id] = version
		}
	}
	return state
}

// SaveUpdateState replaces the file atomically.
func SaveUpdateState(path string, state UpdateState) error {
	automatic := state.AutomaticChecks
	data, err := toml.Marshal(updateStateDocument{Version: 1, AutomaticChecks: &automatic, LastCheck: state.LastCheck.UTC().Truncate(time.Second), Announced: state.Announced})
	if err != nil {
		return err
	}
	if len(data) > maxUpdateStateBytes {
		return ErrLimit
	}
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(directory, ".tentacle-updates-*.toml")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temporary.Name()) }()
	defer temporary.Close()
	if _, err := temporary.Write(data); err != nil {
		return err
	}
	if err := temporary.Sync(); err != nil {
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporary.Name(), path); err != nil {
		return err
	}
	return syncDirectory(directory)
}

// Clone copies the announced versions.
func (state UpdateState) Clone() UpdateState {
	state.Announced = maps.Clone(state.Announced)
	if state.Announced == nil {
		state.Announced = map[string]string{}
	}
	return state
}

// UnannouncedUpdates returns the updates whose version was not announced yet.
func UnannouncedUpdates(updates []AvailableUpdate, announced map[string]string) []AvailableUpdate {
	var result []AvailableUpdate
	for _, update := range updates {
		if updateNotAnnounced(update.AvailableVersion, announced[update.ID]) {
			result = append(result, update)
		}
	}
	return result
}

// Catalogs can temporarily roll back. Do not announce an older or equivalent
// release after already announcing a higher one.
func updateNotAnnounced(available, announced string) bool {
	if announced == "" {
		return true
	}
	newer, err := IsNewerVersion(available, announced)
	if err != nil {
		return available != announced
	}
	return newer
}

// MarkAnnounced records the updates and forgets tentacles that are no longer
// installed. It reports whether anything changed.
func (state *UpdateState) MarkAnnounced(updates []AvailableUpdate, installed []string) bool {
	if state.Announced == nil {
		state.Announced = map[string]string{}
	}
	changed := false
	for _, update := range updates {
		if updateNotAnnounced(update.AvailableVersion, state.Announced[update.ID]) {
			state.Announced[update.ID] = update.AvailableVersion
			changed = true
		}
	}
	for id := range state.Announced {
		if !slices.Contains(installed, id) {
			delete(state.Announced, id)
			changed = true
		}
	}
	return changed
}

// EntryCapabilities lists the capabilities an installed entry was granted,
// using the names repositories declare.
func EntryCapabilities(entry Entry) []string {
	var capabilities []string
	if entry.Presentation {
		capabilities = append(capabilities, "presentation")
	}
	if entry.Interaction {
		capabilities = append(capabilities, "interaction")
	}
	if entry.ReaderSettings {
		capabilities = append(capabilities, "reader-settings")
	}
	if entry.Automation {
		capabilities = append(capabilities, "automation")
	}
	return append(capabilities, entry.RemoteGrants...)
}

// NewUpdatePermissions returns capabilities and conflicts the manifest
// declares that the installed entry does not have. Installation refuses a
// package that disagrees with its catalog entry, so the catalog decides.
func NewUpdatePermissions(entry Entry, manifest Manifest) (capabilities, conflicts []string) {
	current := EntryCapabilities(entry)
	for _, capability := range manifest.Capabilities {
		if !slices.Contains(current, capability) {
			capabilities = append(capabilities, capability)
		}
	}
	for _, conflict := range manifest.Conflicts {
		if !slices.Contains(entry.Conflicts, conflict) {
			conflicts = append(conflicts, conflict)
		}
	}
	return capabilities, conflicts
}
