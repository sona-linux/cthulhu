// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

type updateRecorder struct {
	mutex sync.Mutex
	calls [][]tentacle.AvailableUpdate
}

func (recorder *updateRecorder) announce(_ context.Context, updates []tentacle.AvailableUpdate) bool {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	recorder.calls = append(recorder.calls, updates)
	return true
}

func (recorder *updateRecorder) count() int {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	return len(recorder.calls)
}

func TestBackgroundCheckAnnouncesEachVersionOnce(t *testing.T) {
	owner, _, repository, before := prepareUpgradeFixture(t, "called")
	recorder := &updateRecorder{}
	owner.updates.announce = recorder.announce
	owner.backgroundCheck(context.Background())
	if recorder.count() != 1 {
		t.Fatalf("announcements = %d, want 1", recorder.count())
	}
	update := recorder.calls[0]
	if len(update) != 1 || update[0].ID != before.ID || update[0].AvailableVersion != "0.2" {
		t.Fatalf("announced = %+v", update)
	}
	owner.backgroundCheck(context.Background())
	if recorder.count() != 1 {
		t.Fatal("the same version was announced twice")
	}
	// A restart reads the announced versions from disk.
	state := tentacle.LoadUpdateState(tentacle.UpdateStatePath(owner.registry.Path))
	if state.Announced[before.ID] != "0.2" || state.LastCheck.IsZero() {
		t.Fatalf("saved state = %+v", state)
	}
	snapshot := owner.Snapshot()
	if !snapshot.AutomaticChecks || snapshot.LastCheck.IsZero() || len(snapshot.Updates) != 1 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	updated, failed := owner.UpgradeAll(context.Background(), []tentacle.ManagementRequest{{Action: "upgrade", ID: "echo", URL: repository.URL, ReviewedRevision: repository.Revision}})
	if len(updated) != 1 || len(failed) != 0 || updated[0] != "Echo" {
		t.Fatalf("Update all = %v %+v", updated, failed)
	}
	waitManagedState(t, owner, before.ID, "active")
	if len(owner.Snapshot().Updates) != 0 {
		t.Fatal("update still listed after Update all")
	}
}

func TestUpgradeAllCarriesOnPastFailures(t *testing.T) {
	owner, _, repository, before := prepareUpgradeFixture(t, "called")
	requests := []tentacle.ManagementRequest{
		{Action: "upgrade", ID: "missing", URL: repository.URL, ReviewedRevision: repository.Revision},
		{Action: "remove", ID: before.ID},
		{Action: "upgrade", ID: "echo", URL: repository.URL, ReviewedRevision: repository.Revision},
	}
	updated, failed := owner.UpgradeAll(context.Background(), requests)
	if len(updated) != 1 || len(failed) != 2 {
		t.Fatalf("Update all = %v %+v", updated, failed)
	}
	if failed[1].Err.Error() != "invalid update request" {
		t.Fatalf("non-upgrade request: %v", failed[1].Err)
	}
	message := tentacleUpgradeSummary(len(updated), failed)
	if !strings.HasPrefix(message, "1 tentacle updated. 2 failed: missing, ") {
		t.Fatalf("summary = %q", message)
	}
}

func TestBackgroundCheckFailsSilentlyAndKeepsCatalog(t *testing.T) {
	registryPath := filepath.Join(t.TempDir(), "tentacles.toml")
	owner, _ := managedTentacleFixture(t, registryPath, false)
	origin := "https://example.org/team/tentacles"
	repository := tentacle.Repository{URL: origin, ID: "example.tentacles", Name: "Example", Revision: strings.Repeat("a", 40), Tentacles: []tentacle.Manifest{{FormatVersion: 1, ID: "echo", Name: "Echo", Version: "0.1"}}}
	reachable := true
	owner.fetchRepository = func(ctx context.Context, _ string) (tentacle.Repository, error) {
		if !reachable {
			return tentacle.Repository{}, errors.New("could not resolve host")
		}
		return repository, nil
	}
	recorder := &updateRecorder{}
	owner.updates.announce = recorder.announce
	if err := owner.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := owner.Manage(context.Background(), tentacle.ManagementRequest{Action: "repository-add", URL: origin}); err != nil {
		t.Fatal(err)
	}
	reachable = false
	owner.backgroundCheck(context.Background())
	snapshot := owner.Snapshot()
	if recorder.count() != 0 {
		t.Fatal("a failed check announced something")
	}
	if snapshot.RepositoryErrors[origin] == "" || snapshot.LastCheck.IsZero() || len(snapshot.Repositories) != 1 || snapshot.Repositories[0].Revision != repository.Revision {
		t.Fatalf("snapshot after failed check = %+v", snapshot)
	}
	reachable = true
	owner.backgroundCheck(context.Background())
	if errors := owner.Snapshot().RepositoryErrors; len(errors) != 0 {
		t.Fatalf("error kept after a good check: %v", errors)
	}
	// Turning automatic checks off stops background checks and is saved.
	if err := owner.SetAutomaticChecks(false); err != nil {
		t.Fatal(err)
	}
	owner.fetchRepository = func(context.Context, string) (tentacle.Repository, error) {
		t.Error("checked while automatic checks are off")
		return repository, nil
	}
	owner.backgroundCheck(context.Background())
	if tentacle.LoadUpdateState(tentacle.UpdateStatePath(registryPath)).AutomaticChecks {
		t.Fatal("automatic check setting was not saved")
	}
	if owner.Snapshot().AutomaticChecks {
		t.Fatal("snapshot still reports automatic checks")
	}
}

func TestUserRequestCancelsBackgroundCheck(t *testing.T) {
	registryPath := filepath.Join(t.TempDir(), "tentacles.toml")
	owner, _ := managedTentacleFixture(t, registryPath, false)
	origin := "https://example.org/team/tentacles"
	repository := tentacle.Repository{URL: origin, ID: "example.tentacles", Name: "Example", Revision: strings.Repeat("a", 40), Tentacles: []tentacle.Manifest{{FormatVersion: 1, ID: "echo", Name: "Echo", Version: "0.1"}}}
	var mutex sync.Mutex
	stall := false
	started := make(chan struct{}, 1)
	owner.fetchRepository = func(ctx context.Context, _ string) (tentacle.Repository, error) {
		mutex.Lock()
		waiting := stall
		stall = false
		mutex.Unlock()
		if waiting {
			started <- struct{}{}
			<-ctx.Done()
			return tentacle.Repository{}, ctx.Err()
		}
		return repository, nil
	}
	recorder := &updateRecorder{}
	owner.updates.announce = recorder.announce
	if err := owner.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := owner.Manage(context.Background(), tentacle.ManagementRequest{Action: "repository-add", URL: origin}); err != nil {
		t.Fatal(err)
	}
	mutex.Lock()
	stall = true
	mutex.Unlock()
	checked := make(chan struct{})
	go func() {
		defer close(checked)
		owner.backgroundCheck(context.Background())
	}()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	result, err := owner.CheckForUpdates(ctx)
	if err != nil {
		t.Fatalf("user check was refused: %v", err)
	}
	if result.Failed != 0 {
		t.Fatalf("user check result = %+v", result)
	}
	<-checked
	if recorder.count() != 0 {
		t.Fatal("cancelled background check announced")
	}
	if len(owner.Snapshot().RepositoryErrors) != 0 {
		t.Fatal("cancelled background check recorded an error")
	}
	mutex.Lock()
	stall = true
	mutex.Unlock()
	checked = make(chan struct{})
	go func() {
		defer close(checked)
		owner.backgroundCheck(ctx)
	}()
	<-started
	if err := owner.SetAutomaticChecks(false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-checked:
	case <-ctx.Done():
		t.Fatal("disabling automatic checks did not cancel the running check")
	}
	if len(owner.Snapshot().RepositoryErrors) != 0 {
		t.Fatal("disabling automatic checks recorded a repository failure")
	}
}

func TestUpdateCheckSchedule(t *testing.T) {
	registryPath := filepath.Join(t.TempDir(), "tentacles.toml")
	owner, _ := managedTentacleFixture(t, registryPath, false)
	origin := "https://example.org/team/tentacles"
	repository := tentacle.Repository{URL: origin, ID: "example.tentacles", Name: "Example", Revision: strings.Repeat("a", 40), Tentacles: []tentacle.Manifest{{FormatVersion: 1, ID: "echo", Name: "Echo", Version: "0.1"}}}
	fetched := make(chan struct{}, 8)
	owner.fetchRepository = func(context.Context, string) (tentacle.Repository, error) {
		fetched <- struct{}{}
		return repository, nil
	}
	waits := make(chan time.Duration, 8)
	fire := make(chan time.Time)
	owner.updates.checkNow = make(chan struct{}, 1)
	owner.updates.after = func(wait time.Duration) <-chan time.Time {
		waits <- wait
		return fire
	}
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	var clock sync.Mutex
	owner.updates.now = func() time.Time {
		clock.Lock()
		defer clock.Unlock()
		return now
	}
	if err := owner.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if wait := <-waits; wait != tentacle.UpdateCheckStartDelay {
		t.Fatalf("first wait = %v", wait)
	}
	if err := owner.Manage(context.Background(), tentacle.ManagementRequest{Action: "repository-add", URL: origin}); err != nil {
		t.Fatal(err)
	}
	<-fetched // repository-add
	fire <- now
	<-fetched
	if wait := <-waits; wait != tentacle.UpdateCheckInterval {
		t.Fatalf("second wait = %v", wait)
	}
	// Opening preferences within an hour of a check does not check again.
	owner.RequestStaleCheck()
	select {
	case <-fetched:
		t.Fatal("recent check repeated")
	case <-time.After(100 * time.Millisecond):
	}
	clock.Lock()
	now = now.Add(2 * time.Hour)
	clock.Unlock()
	owner.RequestStaleCheck()
	select {
	case <-fetched:
	case <-time.After(5 * time.Second):
		t.Fatal("stale check did not run")
	}
}

type lockGate struct {
	mutex  sync.Mutex
	locked bool
}

func (gate *lockGate) Locked() bool {
	gate.mutex.Lock()
	defer gate.mutex.Unlock()
	return gate.locked
}

func (gate *lockGate) Suspended() bool { return false }

func TestUpdateAnnouncementWaitsForUnlock(t *testing.T) {
	gate := &lockGate{locked: true}
	posted := make(chan string, 1)
	var actions map[string]string
	announcer := tentacleUpdateAnnouncer{gate: gate, poll: time.Millisecond, post: func(message string, values map[string]string) {
		actions = values
		posted <- message
	}}
	done := make(chan bool, 1)
	updates := []tentacle.AvailableUpdate{{ID: "a", Name: "Weather", AvailableVersion: "1.2"}}
	go func() {
		done <- announcer.wait(context.Background()) && announcer.announce(context.Background(), updates)
	}()
	select {
	case <-posted:
		t.Fatal("announced at the lock screen")
	case <-time.After(20 * time.Millisecond):
	}
	gate.mutex.Lock()
	gate.locked = false
	gate.mutex.Unlock()
	if message := <-posted; message != "Tentacle update available: Weather 1.2." {
		t.Fatalf("message = %q", message)
	}
	if !<-done || actions[openTentacleUpdatesAction] != "Open tentacle updates" {
		t.Fatalf("actions = %v", actions)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	gate.mutex.Lock()
	gate.locked = true
	gate.mutex.Unlock()
	if announcer.wait(ctx) || announcer.announce(ctx, updates) {
		t.Fatal("cancelled announcement reported success")
	}
}

func TestTentacleUpdateMessage(t *testing.T) {
	two := []tentacle.AvailableUpdate{{Name: "Weather", AvailableVersion: "1.2"}, {Name: "Mail", AvailableVersion: "0.4"}}
	if message := tentacleUpdateMessage(two); message != "Tentacle updates available: Weather 1.2, Mail 0.4." {
		t.Fatalf("message = %q", message)
	}
	many := make([]tentacle.AvailableUpdate, 5)
	if message := tentacleUpdateMessage(many); message != "5 tentacle updates available." {
		t.Fatalf("message = %q", message)
	}
}

func TestBackgroundCheckRevalidatesAfterUnlock(t *testing.T) {
	owner, _, _, before := prepareUpgradeFixture(t, "called")
	recorder := &updateRecorder{}
	owner.updates.announce = recorder.announce
	waiting, unlock := make(chan struct{}), make(chan struct{})
	owner.updates.waitToAnnounce = func(ctx context.Context) bool {
		close(waiting)
		select {
		case <-unlock:
			return true
		case <-ctx.Done():
			return false
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		owner.backgroundCheck(ctx)
	}()
	select {
	case <-waiting:
	case <-ctx.Done():
		t.Fatal("background check did not reach the lock gate")
	}
	// A manual check during the wait displays the version to the user.
	result, err := owner.CheckForUpdates(ctx)
	if err != nil || result.Updates != 1 {
		t.Fatalf("manual check = %+v, %v", result, err)
	}
	close(unlock)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("background check did not finish")
	}
	if recorder.count() != 0 {
		t.Fatal("announced an update already shown by the manual check")
	}
	if state := tentacle.LoadUpdateState(tentacle.UpdateStatePath(owner.registry.Path)); state.Announced[before.ID] != "0.2" {
		t.Fatalf("manual update check did not persist the announced version: %+v", state)
	}
}

func TestBackgroundCheckDoesNotAnnounceCachedUpdateAfterFetchFailure(t *testing.T) {
	owner, _, _, _ := prepareUpgradeFixture(t, "called")
	recorder := &updateRecorder{}
	owner.updates.announce = recorder.announce
	owner.fetchRepository = func(context.Context, string) (tentacle.Repository, error) {
		return tentacle.Repository{}, errors.New("offline")
	}
	owner.backgroundCheck(t.Context())
	if recorder.count() != 0 || len(owner.Snapshot().Updates) != 1 {
		t.Fatal("failed check announced a cached update or lost the previous catalog")
	}
}

func TestCatalogRevisionMustMatchReviewedPackage(t *testing.T) {
	owner, _, repository, before := prepareUpgradeFixture(t, "called")
	called := false
	owner.preparePackage = func(context.Context, string, tentacle.Repository, string) (*tentacle.PreparedPackage, error) {
		called = true
		return nil, errors.New("fixture preparation failure")
	}
	for _, revision := range []string{"", before.RepositoryRevision} {
		err := owner.Manage(t.Context(), tentacle.ManagementRequest{Action: "upgrade", ID: "echo", URL: repository.URL, ReviewedRevision: revision})
		if err == nil || !strings.Contains(err.Error(), "catalog changed") || called {
			t.Fatalf("stale reviewed catalog allowed package preparation: %v, %t", err, called)
		}
	}
	if err := owner.Manage(t.Context(), tentacle.ManagementRequest{Action: "upgrade", ID: "echo", URL: repository.URL, ReviewedRevision: repository.Revision}); err == nil || !called {
		t.Fatalf("current review did not reach package preparation: %v, %t", err, called)
	}
}
