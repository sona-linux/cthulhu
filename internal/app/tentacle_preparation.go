// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

// Preparation runs on the caller's worker. Its busy reservation remains owned
// by Manage through the lifecycle reply, including rollback after cancellation.
// A background update check gives way: it is cancelled, and the user's work
// starts once the check has released the reservation.
func (runtime *tentacleRuntime) beginRepositoryWork(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		runtime.mutex.Lock()
		if !runtime.repositoryBusy {
			runtime.repositoryBusy = true
			runtime.repositoryRelease = make(chan struct{})
			runtime.repositoryBackground = nil
			runtime.mutex.Unlock()
			return nil
		}
		cancel, release := runtime.repositoryBackground, runtime.repositoryRelease
		runtime.mutex.Unlock()
		if cancel == nil {
			return tentacle.ErrBusy
		}
		cancel()
		timer := time.NewTimer(5 * time.Second)
		select {
		case <-release:
			timer.Stop()
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
			return tentacle.ErrBusy
		}
	}
}

// beginBackgroundRepositoryWork reserves repository work for an update check
// only when nothing else holds it. cancel ends the check for a user request.
func (runtime *tentacleRuntime) beginBackgroundRepositoryWork(cancel context.CancelFunc) bool {
	runtime.mutex.Lock()
	defer runtime.mutex.Unlock()
	if runtime.repositoryBusy || runtime.disabled || !runtime.updates.state.AutomaticChecks {
		return false
	}
	runtime.repositoryBusy = true
	runtime.repositoryRelease = make(chan struct{})
	runtime.repositoryBackground = cancel
	return true
}

func (runtime *tentacleRuntime) endRepositoryWork() {
	runtime.mutex.Lock()
	runtime.repositoryBusy = false
	runtime.repositoryBackground = nil
	if runtime.repositoryRelease != nil {
		close(runtime.repositoryRelease)
		runtime.repositoryRelease = nil
	}
	runtime.mutex.Unlock()
}

func repositoryForInstallation(snapshot tentacle.Snapshot, request tentacle.ManagementRequest) (tentacle.Repository, error) {
	if request.Entry != nil {
		return tentacle.Repository{}, errors.New("unexpected tentacle entry in installation request")
	}
	if snapshot.Suppressed || snapshot.Message != "" {
		return tentacle.Repository{}, tentacle.ErrUnavailable
	}
	index := slices.IndexFunc(snapshot.Repositories, func(value tentacle.Repository) bool { return value.URL == request.URL })
	if index < 0 {
		return tentacle.Repository{}, errors.New("repository is not configured")
	}
	repository := snapshot.Repositories[index]
	if request.ReviewedRevision == "" || request.ReviewedRevision != repository.Revision {
		return tentacle.Repository{}, errors.New("Repository catalog changed; review the package again before installing or updating.")
	}
	id := tentacle.PackageID(repository, request.ID)
	installed := slices.ContainsFunc(snapshot.Entries, func(value tentacle.EntryStatus) bool { return value.Entry.ID == id })
	if request.Action == "upgrade" && !installed {
		return tentacle.Repository{}, errors.New("tentacle is not installed")
	}
	if request.Action != "upgrade" && installed {
		return tentacle.Repository{}, errors.New("tentacle is already installed")
	}
	if request.Action != "upgrade" && slices.ContainsFunc(snapshot.Entries, func(value tentacle.EntryStatus) bool {
		return value.Entry.FromFile() && value.Entry.LocalID == request.ID
	}) {
		return tentacle.Repository{}, errors.New("this tentacle is already installed from a file; remove that copy before installing it from a repository")
	}
	if request.Action == "upgrade" {
		for _, status := range snapshot.Entries {
			if status.Entry.ID != id {
				continue
			}
			for _, manifest := range repository.Tentacles {
				if manifest.ID != request.ID {
					continue
				}
				if manifest.Version == status.Entry.Version {
					return tentacle.Repository{}, errors.New("tentacle is already at the repository version")
				}
				newer, err := tentacle.IsNewerVersion(manifest.Version, status.Entry.Version)
				if err != nil {
					return tentacle.Repository{}, fmt.Errorf("cannot compare tentacle versions: %w", err)
				}
				if !newer {
					return tentacle.Repository{}, errors.New("repository tentacle version is not newer than installed version")
				}
				break
			}
			break
		}
	}
	return repository, nil
}

func (runtime *tentacleRuntime) prepareManagedPackage(ctx context.Context, repository tentacle.Repository, id string) (*tentacle.PreparedPackage, error) {
	prepare := runtime.preparePackage
	if prepare == nil {
		prepare = tentacle.PreparePackage
	}
	prepareCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	stop := context.AfterFunc(runtime.lifecycleContext, cancel)
	prepared, err := prepare(prepareCtx, tentacle.PackageRoot(runtime.registry.Path), repository, id)
	stop()
	cancel()
	return prepared, err
}

// fileInstallation checks a file-install request against the current state
// and returns the registry operation: add, or update to replace an earlier
// copy installed from a file.
func fileInstallation(snapshot tentacle.Snapshot, request tentacle.ManagementRequest) (string, error) {
	if request.Entry != nil || request.URL != "" {
		return "", errors.New("unexpected repository or entry in package file request")
	}
	if snapshot.Suppressed || snapshot.Message != "" {
		return "", tentacle.ErrUnavailable
	}
	if !filepath.IsAbs(request.Path) || request.ID == "" || request.SHA256 == "" {
		return "", errors.New("package file request needs a full path, its reviewed ID and digest")
	}
	operation := "add"
	for _, status := range snapshot.Entries {
		entry := status.Entry
		if entry.LocalID != request.ID {
			continue
		}
		if !entry.FromFile() {
			return "", errors.New("this tentacle is already installed from a repository; remove that copy before installing it from a file")
		}
		operation = "update"
	}
	return operation, nil
}

func (runtime *tentacleRuntime) prepareManagedFile(ctx context.Context, request tentacle.ManagementRequest) (*tentacle.PreparedPackage, error) {
	prepareCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	stop := context.AfterFunc(runtime.lifecycleContext, cancel)
	prepared, err := tentacle.PrepareFilePackage(prepareCtx, tentacle.PackageRoot(runtime.registry.Path), request.Path, request.ID, request.SHA256)
	stop()
	cancel()
	return prepared, err
}

func (runtime *tentacleRuntime) fetchManagedRepository(ctx context.Context, origin string) (tentacle.Repository, error) {
	return runtime.fetchManagedRepositoryWithin(ctx, origin, 45*time.Second)
}

func (runtime *tentacleRuntime) fetchManagedRepositoryWithin(ctx context.Context, origin string, limit time.Duration) (tentacle.Repository, error) {
	fetch := runtime.fetchRepository
	if fetch == nil {
		fetch = tentacle.FetchRepository
	}
	// Fetch on the Preferences worker, leaving lifecycle and native input
	// free to disable, revoke, and process failures while the network waits.
	fetchCtx, cancel := context.WithTimeout(ctx, limit)
	stop := context.AfterFunc(runtime.lifecycleContext, cancel)
	repository, err := fetch(fetchCtx, origin)
	stop()
	cancel()
	return repository, err
}
