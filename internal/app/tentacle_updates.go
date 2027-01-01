// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

// Each repository gets this long in a background check. A server that does
// not answer is skipped silently and tried again at the next check.
const backgroundRepositoryLimit = 30 * time.Second

// tentacleUpdates holds update check state. Fields marked as guarded use the
// runtime mutex; the channels and function values are set before Start.
type tentacleUpdates struct {
	statePath string
	saveMutex sync.Mutex           // Serializes persistence without holding the runtime mutex.
	state     tentacle.UpdateState // guarded
	errors    map[string]string    // guarded: last failed check by repository origin
	checkNow  chan struct{}
	changes   chan struct{}
	// announce presents updates found by a background check. It returns
	// false when they could not be presented, so they stay unannounced.
	announce func(context.Context, []tentacle.AvailableUpdate) bool
	// Wait outside the repository reservation while the desktop is locked.
	waitToAnnounce func(context.Context) bool
	now            func() time.Time
	after          func(time.Duration) <-chan time.Time
}

func newTentacleUpdates(registryPath string) tentacleUpdates {
	path := tentacle.UpdateStatePath(registryPath)
	return tentacleUpdates{statePath: path, state: tentacle.LoadUpdateState(path), errors: map[string]string{},
		checkNow: make(chan struct{}, 1), changes: make(chan struct{}, 1), now: time.Now, after: time.After}
}

// tentacleChanges wakes an open Preferences window to show a new snapshot.
func (runtime *tentacleRuntime) tentacleChanges() <-chan struct{} {
	if runtime == nil {
		return nil
	}
	return runtime.updates.changes
}

func (runtime *tentacleRuntime) signalTentacleChange() {
	select {
	case runtime.updates.changes <- struct{}{}:
	default:
	}
}

// RequestStaleCheck starts a background check when automatic checks are on
// and the last check is older than an hour. Preferences calls it when the Tentacles page opens.
func (runtime *tentacleRuntime) RequestStaleCheck() {
	if runtime == nil || runtime.registry == nil || runtime.updates.checkNow == nil {
		return
	}
	if !runtime.checkIsStale() {
		return
	}
	select {
	case runtime.updates.checkNow <- struct{}{}:
	default:
	}
}

// runUpdateChecks schedules background checks until the runtime stops.
func (runtime *tentacleRuntime) runUpdateChecks(ctx context.Context) {
	wait := tentacle.UpdateCheckStartDelay
	for {
		select {
		case <-ctx.Done():
			return
		case <-runtime.updates.after(wait):
		case <-runtime.updates.checkNow:
			// A request queued during a check may already have been satisfied.
			if !runtime.checkIsStale() {
				continue
			}
		}
		runtime.backgroundCheck(ctx)
		wait = tentacle.UpdateCheckInterval
	}
}

func (runtime *tentacleRuntime) checkIsStale() bool {
	runtime.mutex.Lock()
	defer runtime.mutex.Unlock()
	return runtime.updates.state.AutomaticChecks && runtime.updates.now().Sub(runtime.updates.state.LastCheck) >= tentacle.UpdateCheckStaleAfter
}

func (runtime *tentacleRuntime) backgroundCheck(ctx context.Context) {
	checkCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if !runtime.beginBackgroundRepositoryWork(cancel) {
		return
	}
	snapshot := runtime.Snapshot()
	if snapshot.Suppressed || snapshot.Message != "" || len(snapshot.Repositories) == 0 {
		runtime.endRepositoryWork()
		return
	}
	failed := runtime.checkRepositories(checkCtx, snapshot.Repositories, backgroundRepositoryLimit)
	if checkCtx.Err() == nil {
		runtime.debugCheck("background tentacle update check", failed)
		runtime.finishCheck()
	}
	runtime.endRepositoryWork()
	if checkCtx.Err() != nil || runtime.updates.announce == nil || len(runtime.unannouncedUpdates(failed)) == 0 {
		return
	}
	if runtime.updates.waitToAnnounce != nil && !runtime.updates.waitToAnnounce(checkCtx) {
		return
	}
	// A user may have updated, removed or manually checked a package while
	// the screen was locked. Re-read the current state before announcing.
	if !runtime.beginBackgroundRepositoryWork(cancel) {
		return
	}
	defer runtime.endRepositoryWork()
	updates := runtime.unannouncedUpdates(failed)
	if checkCtx.Err() == nil && len(updates) != 0 && runtime.updates.announce(checkCtx, updates) {
		runtime.markAnnounced(updates)
	}
}

func (runtime *tentacleRuntime) unannouncedUpdates(failed []string) []tentacle.AvailableUpdate {
	runtime.mutex.Lock()
	defer runtime.mutex.Unlock()
	updates := tentacle.UnannouncedUpdates(runtime.snapshot.Updates, runtime.updates.state.Announced)
	return slices.DeleteFunc(updates, func(update tentacle.AvailableUpdate) bool {
		return slices.Contains(failed, update.RepositoryURL) || runtime.updates.errors[update.RepositoryURL] != ""
	})
}

// checkRepositories fetches and commits every repository one at a time.
// The caller holds the repository reservation. It returns failed origins.
func (runtime *tentacleRuntime) checkRepositories(ctx context.Context, repositories []tentacle.Repository, limit time.Duration) []string {
	var failed []string
	for _, repository := range repositories {
		if ctx.Err() != nil {
			break
		}
		fetched, err := runtime.fetchManagedRepositoryWithin(ctx, repository.URL, limit)
		if err == nil {
			err = runtime.commitRepository(ctx, fetched)
		}
		if ctx.Err() != nil {
			break
		}
		runtime.mutex.Lock()
		if err != nil {
			runtime.updates.errors[repository.URL] = err.Error()
		} else {
			delete(runtime.updates.errors, repository.URL)
		}
		runtime.mutex.Unlock()
		if err != nil {
			failed = append(failed, repository.URL)
			if runtime.logger != nil {
				runtime.logger.Debug("tentacle repository update check failed", "repository", repository.URL, "error", err)
			}
		}
	}
	runtime.signalTentacleChange()
	return failed
}

func (runtime *tentacleRuntime) debugCheck(message string, failed []string) {
	if runtime.logger != nil {
		runtime.logger.Debug(message, "failed", failed)
	}
}

// commitRepository queues a fetched catalog for the lifecycle owner.
func (runtime *tentacleRuntime) commitRepository(ctx context.Context, repository tentacle.Repository) error {
	call := tentacleManagementCall{ctx: ctx, request: tentacle.ManagementRequest{Action: "repository-refresh", URL: repository.URL},
		result: make(chan error, 1), repository: &repository}
	select {
	case runtime.requests <- call:
	case <-ctx.Done():
		return ctx.Err()
	case <-runtime.done:
		return tentacle.ErrUnavailable
	}
	select {
	case err := <-call.result:
		return err
	case <-runtime.lifecycleContext.Done():
		return tentacle.ErrUnavailable
	case <-runtime.done:
		return tentacle.ErrUnavailable
	}
}

// finishCheck records the check time even when some repositories failed.
func (runtime *tentacleRuntime) finishCheck() {
	runtime.mutex.Lock()
	runtime.updates.state.LastCheck = runtime.updates.now()
	runtime.mutex.Unlock()
	runtime.persistUpdateState()
	runtime.signalTentacleChange()
}

func (runtime *tentacleRuntime) markAnnounced(updates []tentacle.AvailableUpdate) {
	runtime.mutex.Lock()
	installed := make([]string, 0, len(runtime.snapshot.Entries))
	for _, status := range runtime.snapshot.Entries {
		installed = append(installed, status.Entry.ID)
	}
	changed := runtime.updates.state.MarkAnnounced(updates, installed)
	runtime.mutex.Unlock()
	if changed {
		runtime.persistUpdateState()
	}
}

func (runtime *tentacleRuntime) persistUpdateState() {
	if err := runtime.saveUpdateState(); err != nil && runtime.logger != nil {
		runtime.logger.Warn("save tentacle update state", "error", err)
	}
}

func (runtime *tentacleRuntime) saveUpdateState() error {
	if runtime.updates.statePath == "" {
		return nil
	}
	// Read the latest state after taking the save lock, so an older check
	// cannot overwrite a newly saved automatic-check preference or version.
	runtime.updates.saveMutex.Lock()
	defer runtime.updates.saveMutex.Unlock()
	runtime.mutex.Lock()
	state := runtime.updates.state.Clone()
	runtime.mutex.Unlock()
	return tentacle.SaveUpdateState(runtime.updates.statePath, state)
}

// tentacleCheckResult summarizes a check the user asked for.
type tentacleCheckResult struct {
	Updates int
	Failed  int
}

// CheckForUpdates checks every repository for the user. Updates found here
// are shown on the page, so they are not announced again later.
func (runtime *tentacleRuntime) CheckForUpdates(ctx context.Context) (tentacleCheckResult, error) {
	if runtime == nil || runtime.registry == nil {
		return tentacleCheckResult{}, tentacle.ErrUnavailable
	}
	if err := runtime.beginRepositoryWork(ctx); err != nil {
		return tentacleCheckResult{}, err
	}
	defer runtime.endRepositoryWork()
	snapshot := runtime.Snapshot()
	if snapshot.Suppressed {
		return tentacleCheckResult{}, tentacle.ErrDisabled
	}
	if snapshot.Message != "" {
		// The registry is loading or failed to load; its entries are unknown.
		return tentacleCheckResult{}, errors.New(snapshot.Message)
	}
	failed := runtime.checkRepositories(ctx, snapshot.Repositories, 45*time.Second)
	if err := ctx.Err(); err != nil {
		return tentacleCheckResult{}, err
	}
	runtime.debugCheck("tentacle update check", failed)
	runtime.finishCheck()
	updates := runtime.Snapshot().Updates
	runtime.markAnnounced(updates)
	return tentacleCheckResult{Updates: len(updates), Failed: len(failed)}, nil
}

// SetAutomaticChecks saves the computer-wide update check setting.
func (runtime *tentacleRuntime) SetAutomaticChecks(enabled bool) error {
	if runtime == nil || runtime.registry == nil {
		return tentacle.ErrUnavailable
	}
	runtime.mutex.Lock()
	if runtime.disabled {
		runtime.mutex.Unlock()
		return tentacle.ErrDisabled
	}
	runtime.updates.state.AutomaticChecks = enabled
	cancel := runtime.repositoryBackground
	runtime.mutex.Unlock()
	if !enabled && cancel != nil {
		cancel()
	}
	runtime.signalTentacleChange()
	return runtime.saveUpdateState()
}

// tentacleUpgradeFailure names an update that did not complete.
type tentacleUpgradeFailure struct {
	Name string
	Err  error
}

// UpgradeAll runs reviewed upgrades one at a time and carries on past
// failures. Each request is an ordinary upgrade with its own conflicts.
func (runtime *tentacleRuntime) UpgradeAll(ctx context.Context, requests []tentacle.ManagementRequest) ([]string, []tentacleUpgradeFailure) {
	var updated []string
	var failed []tentacleUpgradeFailure
	names := map[string]string{}
	for _, update := range runtime.Snapshot().Updates {
		names[update.RepositoryURL+"\x00"+update.LocalID] = update.Name
	}
	for _, request := range requests {
		name := names[request.URL+"\x00"+request.ID]
		if name == "" {
			name = request.ID
		}
		if request.Action != "upgrade" || len(request.Upgrades) != 0 {
			failed = append(failed, tentacleUpgradeFailure{Name: name, Err: errors.New("invalid update request")})
			continue
		}
		if err := ctx.Err(); err != nil {
			failed = append(failed, tentacleUpgradeFailure{Name: name, Err: err})
			continue
		}
		if err := runtime.Manage(ctx, request); err != nil {
			failed = append(failed, tentacleUpgradeFailure{Name: name, Err: err})
			continue
		}
		updated = append(updated, name)
	}
	return updated, failed
}

// updateSnapshotFields adds update check state to a snapshot copy. The
// caller holds the runtime mutex.
func (runtime *tentacleRuntime) updateSnapshotFields(snapshot *tentacle.Snapshot) {
	snapshot.AutomaticChecks = runtime.updates.state.AutomaticChecks
	snapshot.LastCheck = runtime.updates.state.LastCheck
	snapshot.RepositoryErrors = nil
	for origin, message := range runtime.updates.errors {
		if slices.ContainsFunc(snapshot.Repositories, func(repository tentacle.Repository) bool { return repository.URL == origin }) {
			if snapshot.RepositoryErrors == nil {
				snapshot.RepositoryErrors = map[string]string{}
			}
			snapshot.RepositoryErrors[origin] = message
		}
	}
}

// openTentacleUpdatesAction is the notification action that opens the
// Tentacles page of Preferences.
const openTentacleUpdatesAction = "open-tentacle-updates"

// tentacleUpdateMessage names a few updates, or counts many.
func tentacleUpdateMessage(updates []tentacle.AvailableUpdate) string {
	if len(updates) > 4 {
		return i18n.Format("{0} tentacle updates available.", strconv.Itoa(len(updates)))
	}
	names := make([]string, 0, len(updates))
	for _, update := range updates {
		names = append(names, i18n.Format("{0} {1}", update.Name, update.AvailableVersion))
	}
	return i18n.NFormat("Tentacle update available: {0}.", "Tentacle updates available: {0}.", len(updates), strings.Join(names, ", "))
}

// tentacleUpdateAnnouncer posts update notifications once the screen is
// unlocked, so an announcement made at a lock screen is not lost.
type tentacleUpdateAnnouncer struct {
	gate interface {
		Locked() bool
		Suspended() bool
	}
	post func(message string, actions map[string]string)
	poll time.Duration
}

func (announcer tentacleUpdateAnnouncer) wait(ctx context.Context) bool {
	for announcer.gate != nil && (announcer.gate.Locked() || announcer.gate.Suspended()) {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(announcer.poll):
		}
	}
	return ctx.Err() == nil
}

func (announcer tentacleUpdateAnnouncer) announce(ctx context.Context, updates []tentacle.AvailableUpdate) bool {
	if ctx.Err() != nil || announcer.gate != nil && (announcer.gate.Locked() || announcer.gate.Suspended()) {
		return false
	}
	announcer.post(tentacleUpdateMessage(updates), map[string]string{openTentacleUpdatesAction: i18n.T("Open tentacle updates")})
	return true
}
