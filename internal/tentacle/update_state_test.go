// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

func TestUpdateStateDefaultsWhenMissingOrDamaged(t *testing.T) {
	directory := t.TempDir()
	path := UpdateStatePath(filepath.Join(directory, "tentacles.toml"))
	if filepath.Base(path) != "tentacle-updates.toml" {
		t.Fatalf("path = %s", path)
	}
	if state := LoadUpdateState(path); !state.AutomaticChecks || !state.LastCheck.IsZero() || len(state.Announced) != 0 {
		t.Fatalf("missing file state = %+v", state)
	}
	if err := os.WriteFile(path, []byte("version = [broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if state := LoadUpdateState(path); !state.AutomaticChecks || len(state.Announced) != 0 {
		t.Fatalf("damaged file state = %+v", state)
	}
	if err := os.WriteFile(path, []byte("version = 2\nautomatic-checks = false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if state := LoadUpdateState(path); !state.AutomaticChecks {
		t.Fatal("unknown version was trusted")
	}
}

func TestUpdateStateRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "tentacle-updates.toml")
	checked := time.Date(2026, 12, 21, 10, 30, 0, 0, time.UTC)
	want := UpdateState{AutomaticChecks: false, LastCheck: checked, Announced: map[string]string{"example/echo": "0.2"}}
	if err := SaveUpdateState(path, want); err != nil {
		t.Fatal(err)
	}
	got := LoadUpdateState(path)
	if got.AutomaticChecks || !got.LastCheck.Equal(checked) || got.Announced["example/echo"] != "0.2" || len(got.Announced) != 1 {
		t.Fatalf("state = %+v", got)
	}
	// Unknown fields from a newer reader do not discard the state.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append([]byte("future-field = true\n"), data...), 0600); err != nil {
		t.Fatal(err)
	}
	if got := LoadUpdateState(path); got.AutomaticChecks || got.Announced["example/echo"] != "0.2" {
		t.Fatalf("state with unknown field = %+v", got)
	}
}

func TestAnnouncedUpdatesAreFilteredAndPruned(t *testing.T) {
	updates := []AvailableUpdate{{ID: "a", AvailableVersion: "1.1"}, {ID: "b", AvailableVersion: "2.0"}}
	state := DefaultUpdateState()
	state.Announced["a"] = "1.1"
	state.Announced["gone"] = "9"
	unannounced := UnannouncedUpdates(updates, state.Announced)
	if len(unannounced) != 1 || unannounced[0].ID != "b" {
		t.Fatalf("unannounced = %+v", unannounced)
	}
	if !state.MarkAnnounced(unannounced, []string{"a", "b"}) {
		t.Fatal("marking reported no change")
	}
	if state.Announced["b"] != "2.0" || state.Announced["gone"] != "" || len(state.Announced) != 2 {
		t.Fatalf("announced = %+v", state.Announced)
	}
	if state.MarkAnnounced(unannounced, []string{"a", "b"}) {
		t.Fatal("repeat marking reported a change")
	}
	// A rolled-back catalog must not repeat a previously announced release
	// or lower the stored high-water version.
	older := []AvailableUpdate{{ID: "b", AvailableVersion: "1.9"}}
	if len(UnannouncedUpdates(older, state.Announced)) != 0 || state.MarkAnnounced(older, []string{"a", "b"}) || state.Announced["b"] != "2.0" {
		t.Fatalf("older catalog changed announced versions: %+v", state.Announced)
	}
	// A newer version of an announced update is announced again.
	if got := UnannouncedUpdates([]AvailableUpdate{{ID: "a", AvailableVersion: "1.2"}}, state.Announced); len(got) != 1 {
		t.Fatalf("newer version filtered: %+v", got)
	}
}

func TestNewUpdatePermissions(t *testing.T) {
	entry := Entry{Presentation: true, Interaction: true, RemoteGrants: []string{"output-observe"}, Conflicts: []string{"old"}}
	same := Manifest{Capabilities: []string{"presentation", "interaction", "output-observe"}, Conflicts: []string{"old"}}
	if capabilities, conflicts := NewUpdatePermissions(entry, same); len(capabilities) != 0 || len(conflicts) != 0 {
		t.Fatalf("unchanged update needs review: %v %v", capabilities, conflicts)
	}
	fewer := Manifest{Capabilities: []string{"presentation"}}
	if capabilities, conflicts := NewUpdatePermissions(entry, fewer); len(capabilities) != 0 || len(conflicts) != 0 {
		t.Fatalf("reduced update needs review: %v %v", capabilities, conflicts)
	}
	more := Manifest{Capabilities: []string{"presentation", "interaction", "automation", "keyboard-inject"}, Conflicts: []string{"old", "new"}}
	capabilities, conflicts := NewUpdatePermissions(entry, more)
	if !slices.Equal(capabilities, []string{"automation", "keyboard-inject"}) || !slices.Equal(conflicts, []string{"new"}) {
		t.Fatalf("new permissions = %v %v", capabilities, conflicts)
	}
}

func TestUpdateStateIgnoresFIFO(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tentacle-updates.toml")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan UpdateState, 1)
	go func() { done <- LoadUpdateState(path) }()
	select {
	case state := <-done:
		if !state.AutomaticChecks {
			t.Fatal("FIFO did not use default update state")
		}
	case <-time.After(time.Second):
		t.Fatal("loading update state blocked on a FIFO")
	}
}
