// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/preferences"
	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

type installTransport func(*http.Request) (*http.Response, error)

func (transport installTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func installFixture(t *testing.T) (tentacle.Repository, []byte) {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "called")
	manifest := fmt.Sprintf("format-version=1\nid='echo'\nname='Echo'\nversion='0.1'\nruntime='native'\nplatforms=['linux']\nentry-point=['bin/echo','-test.run=^TestTentacleReaderPeer$','--','reader-peer',%q]\napis=['commands']\ncapabilities=[]\n[protocol]\nmajor=1\nminor=0\n", marker)
	var data bytes.Buffer
	// These fixtures test package installation, not compression ratios. This
	// also keeps repeated update fixtures cheap under the race detector.
	compressed, err := gzip.NewWriterLevel(&data, gzip.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	archive := tar.NewWriter(compressed)
	for _, item := range []struct {
		name string
		data []byte
		mode int64
	}{{"tentacle.toml", []byte(manifest), 0644}, {"bin/echo", binary, 0755}} {
		if err := archive.WriteHeader(&tar.Header{Name: item.name, Size: int64(len(item.data)), Mode: item.mode}); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write(item.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data.Bytes())
	repository := tentacle.Repository{URL: "https://example.org/team/tentacles", ID: "example.tentacles", Name: "Example", Revision: strings.Repeat("a", 40), Tentacles: []tentacle.Manifest{{FormatVersion: 1, ID: "echo", Name: "Echo", Version: "0.1", Releases: []tentacle.Release{{Platform: "linux", Architecture: runtime.GOARCH, URL: "https://example.org/release.tar.gz", SHA256: fmt.Sprintf("%x", digest)}}}}}
	return repository, data.Bytes()
}

func setInstallTransport(t *testing.T, transport installTransport) {
	t.Helper()
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previous })
}

func TestRepositoryPackageInstallEnableDisableRemoveAndOfflineRestart(t *testing.T) {
	testRepositoryPackageInstall(t, false)
}

func TestSupervisedRepositoryPackageInstall(t *testing.T) {
	testRepositoryPackageInstall(t, true)
}

func testRepositoryPackageInstall(t *testing.T, contained bool) {
	repository, data := installFixture(t)
	downloads := 0
	setInstallTransport(t, func(*http.Request) (*http.Response, error) {
		downloads++
		return &http.Response{StatusCode: 200, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data)), Header: make(http.Header)}, nil
	})
	registryPath := filepath.Join(t.TempDir(), "tentacles.toml")
	owner, bindings := managedTentacleFixture(t, registryPath, contained)
	if binary := os.Getenv("CTHULHU_TENTACLE_GUARDIAN_BINARY"); contained && binary != "" {
		owner.guardianProgram = []string{binary, "--tentacle-guardian"}
	}
	owner.fetchRepository = func(context.Context, string) (tentacle.Repository, error) { return repository, nil }
	if err := owner.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := owner.Manage(context.Background(), tentacle.ManagementRequest{Action: "repository-add", URL: repository.URL}); err != nil {
		t.Fatal(err)
	}
	if err := owner.Manage(context.Background(), tentacle.ManagementRequest{Action: "install", ID: "echo", URL: repository.URL, ReviewedRevision: repository.Revision}); err != nil {
		t.Fatal(err)
	}
	id := tentacle.PackageID(repository, "echo")
	waitManagedState(t, owner, id, "disabled")
	entry := owner.Snapshot().Entries[0].Entry
	if entry.Enabled || downloads != 1 {
		t.Fatal(entry, downloads)
	}
	if err := owner.Manage(context.Background(), tentacle.ManagementRequest{Action: "install-enable", ID: "echo", URL: repository.URL, ReviewedRevision: repository.Revision}); err == nil {
		t.Fatal("duplicate install accepted")
	}
	manageTentacle(t, owner, "enable", id, nil)
	waitManagedState(t, owner, id, "active")
	owner.Invoke(context.Background(), bindings.TentacleBindings()[0].Command)
	waitTentacle(t, func() bool { _, err := os.Stat(entry.Program[len(entry.Program)-1]); return err == nil })
	manageTentacle(t, owner, "disable", id, nil)
	waitManagedState(t, owner, id, "disabled")
	if _, err := os.Stat(entry.Program[0]); err != nil {
		t.Fatal("disable deleted package", err)
	}
	manageTentacle(t, owner, "enable", id, nil)
	waitManagedState(t, owner, id, "active")
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := owner.Stop(shutdown); err != nil {
		t.Fatal(err)
	}
	restarted, _ := managedTentacleFixture(t, registryPath, contained)
	if binary := os.Getenv("CTHULHU_TENTACLE_GUARDIAN_BINARY"); contained && binary != "" {
		restarted.guardianProgram = []string{binary, "--tentacle-guardian"}
	}
	restarted.fetchRepository = func(context.Context, string) (tentacle.Repository, error) {
		t.Error("restart fetched catalog")
		return repository, nil
	}
	if err := restarted.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitManagedState(t, restarted, id, "active")
	if downloads != 1 {
		t.Fatal("enable/restart downloaded update", downloads)
	}
	if err := restarted.Manage(context.Background(), tentacle.ManagementRequest{Action: "repository-remove", URL: repository.URL}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(entry.Program[0]); err != nil {
		t.Fatal("source removal deleted package", err)
	}
	manageTentacle(t, restarted, "remove", id, nil)
	waitTentacle(t, func() bool { _, err := os.Stat(entry.PackageDirectory); return os.IsNotExist(err) })
	disk, err := (&tentacle.Registry{Path: registryPath}).Load()
	if err != nil || len(disk) != 0 {
		t.Fatal(disk, err)
	}
}

func TestRepositoryPackageInstallFailureCancellationAndChangedCatalog(t *testing.T) {
	repository, data := installFixture(t)
	for _, problem := range []string{"save failure", "cancel during download", "catalog changed", "emergency disable"} {
		t.Run(problem, func(t *testing.T) {
			registryPath := filepath.Join(t.TempDir(), "tentacles.toml")
			registry := &tentacle.Registry{Path: registryPath}
			if _, err := registry.Load(); err != nil {
				t.Fatal(err)
			}
			if err := registry.SaveState(nil, []tentacle.Repository{repository}); err != nil {
				t.Fatal(err)
			}
			owner, _ := managedTentacleFixture(t, registryPath, false)
			if err := owner.Start(context.Background()); err != nil {
				t.Fatal(err)
			}
			waitTentacle(t, func() bool { return len(owner.Snapshot().Repositories) == 1 })
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			setInstallTransport(t, func(request *http.Request) (*http.Response, error) {
				switch problem {
				case "save failure":
					if err := os.WriteFile(registryPath, []byte("# external edit\n"), 0600); err != nil {
						t.Fatal(err)
					}
				case "cancel during download":
					cancel()
				case "catalog changed":
					if err := owner.Manage(context.Background(), tentacle.ManagementRequest{Action: "repository-remove", URL: repository.URL}); err != nil {
						t.Fatal(err)
					}
				case "emergency disable":
					owner.Disable()
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), Header: make(http.Header)}, nil
			})
			if err := owner.Manage(ctx, tentacle.ManagementRequest{Action: "install-enable", ID: "echo", URL: repository.URL, ReviewedRevision: repository.Revision}); err == nil {
				t.Fatal("failed installation accepted")
			}
			if len(owner.Snapshot().Entries) != 0 {
				t.Fatal("failed installation registered entry")
			}
			files, err := os.ReadDir(tentacle.PackageRoot(registryPath))
			if !os.IsNotExist(err) && err != nil {
				t.Fatal(err)
			}
			if len(files) != 0 {
				t.Fatal("failed installation left files", files)
			}
		})
	}
}

func TestInstallEnableReportsActivationAndDisablesFailedStarts(t *testing.T) {
	for _, problem := range []string{"none", "manager", "program", "registration", "bindings"} {
		t.Run(problem, func(t *testing.T) {
			repository, data := installFixture(t)
			setInstallTransport(t, func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), Header: make(http.Header)}, nil
			})
			registryPath := filepath.Join(t.TempDir(), "tentacles.toml")
			owner, bindings := managedTentacleFixture(t, registryPath, false)
			if problem == "manager" {
				owner.newManager = func() (*tentacle.Manager, error) { return nil, errors.New("fixture containment unavailable") }
			}
			bindings.reject = problem == "bindings"
			owner.preparePackage = func(ctx context.Context, root string, repo tentacle.Repository, id string) (*tentacle.PreparedPackage, error) {
				prepared, err := tentacle.PreparePackage(ctx, root, repo, id)
				if err == nil {
					if problem == "program" {
						if err := os.Remove(prepared.Entry.Program[0]); err != nil {
							t.Fatal(err)
						}
					}
					if problem == "registration" {
						prepared.Entry.Program[len(prepared.Entry.Program)-1] = filepath.Join(t.TempDir(), "bad-startup")
					}
				}
				return prepared, err
			}
			owner.fetchRepository = func(context.Context, string) (tentacle.Repository, error) { return repository, nil }
			if err := owner.Start(context.Background()); err != nil {
				t.Fatal(err)
			}
			if err := owner.Manage(context.Background(), tentacle.ManagementRequest{Action: "repository-add", URL: repository.URL}); err != nil {
				t.Fatal(err)
			}
			worker := newPreferencesWorker(owner.logger, config.DefaultSettings(), nil)
			worker.tentacles = owner
			response := worker.manageTentacle(context.Background(), preferences.Request{Tentacle: &tentacle.ManagementRequest{Action: "install-enable", URL: repository.URL, ID: "echo", ReviewedRevision: repository.Revision}})
			if response.Accepted != (problem == "none") {
				t.Fatalf("unexpected installation response: %+v", response)
			}
			if response.Tentacles == nil || len(response.Tentacles.Entries) != 1 {
				t.Fatalf("missing installed state: %+v", response)
			}
			status := response.Tentacles.Entries[0]
			if problem == "none" {
				if status.State != "active" || !status.Entry.Enabled || !strings.Contains(response.Message, "active") {
					t.Fatalf("success before activation: %+v %s", status, response.Message)
				}
			} else {
				if status.Entry.Enabled || status.Message == "" || strings.Contains(response.Message, "installed and") {
					t.Fatalf("failed startup reported success: %+v %s", status, response.Message)
				}
				if len(bindings.TentacleBindings()) != 0 {
					t.Fatal("failed startup retained bindings")
				}
				if err := owner.Manage(context.Background(), tentacle.ManagementRequest{Action: "enable", ID: status.Entry.ID}); err == nil {
					t.Fatal("failed enable reported success")
				}
			}
			disk, err := (&tentacle.Registry{Path: registryPath}).Load()
			if err != nil || len(disk) != 1 || disk[0].Enabled != (problem == "none") {
				t.Fatalf("incorrect persisted enablement: %+v %v", disk, err)
			}
		})
	}
}

func TestFilePackageInstallReplaceAndSourceConflicts(t *testing.T) {
	repository, data := installFixture(t)
	setInstallTransport(t, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data)), Header: make(http.Header)}, nil
	})
	filename := filepath.Join(t.TempDir(), "echo-0.1-linux.tar.gz")
	if err := os.WriteFile(filename, data, 0644); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	registryPath := filepath.Join(t.TempDir(), "tentacles.toml")
	owner, bindings := managedTentacleFixture(t, registryPath, false)
	owner.fetchRepository = func(context.Context, string) (tentacle.Repository, error) { return repository, nil }
	if err := owner.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	fileInstall := func(action, sha string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return owner.Manage(ctx, tentacle.ManagementRequest{Action: action, ID: "echo", Path: filename, SHA256: sha})
	}
	if err := fileInstall("file-install-enable", digest); err != nil {
		t.Fatal(err)
	}
	id := tentacle.FilePackageID("echo")
	waitManagedState(t, owner, id, "active")
	first := owner.Snapshot().Entries[0].Entry
	if !first.FromFile() || !first.Enabled || first.Version != "0.1" {
		t.Fatal("file install", first)
	}
	owner.Invoke(context.Background(), bindings.TentacleBindings()[0].Command)
	waitTentacle(t, func() bool { _, err := os.Stat(first.Program[len(first.Program)-1]); return err == nil })

	// Reinstalling a file replaces the copy, keeps it enabled and retires
	// the old package directory.
	if err := fileInstall("file-install", digest); err != nil {
		t.Fatal(err)
	}
	waitManagedState(t, owner, id, "active")
	entries := owner.Snapshot().Entries
	if len(entries) != 1 || !entries[0].Entry.Enabled || entries[0].Entry.PackageDirectory == first.PackageDirectory {
		t.Fatal("replacement", entries)
	}
	waitTentacle(t, func() bool { _, err := os.Stat(first.PackageDirectory); return os.IsNotExist(err) })

	// Bytes other than the reviewed ones are never installed.
	if err := os.WriteFile(filename, append(slices.Clone(data), 0), 0644); err != nil {
		t.Fatal(err)
	}
	if err := fileInstall("file-install", digest); err == nil || !strings.Contains(err.Error(), "changed after it was reviewed") {
		t.Fatal("changed file installed", err)
	}
	if err := os.WriteFile(filename, data, 0644); err != nil {
		t.Fatal(err)
	}
	for _, request := range []tentacle.ManagementRequest{
		{Action: "enable", ID: id, Path: filename},
		{Action: "file-install", ID: "echo", Path: "echo.tar.gz", SHA256: digest},
		{Action: "file-install", ID: "echo", Path: filename, SHA256: digest, URL: repository.URL},
	} {
		if err := owner.Manage(context.Background(), request); err == nil {
			t.Fatal("malformed file request accepted", request)
		}
	}

	// One source per tentacle when a file copy is involved.
	if err := owner.Manage(context.Background(), tentacle.ManagementRequest{Action: "repository-add", URL: repository.URL}); err != nil {
		t.Fatal(err)
	}
	if err := owner.Manage(context.Background(), tentacle.ManagementRequest{Action: "install", ID: "echo", URL: repository.URL, ReviewedRevision: repository.Revision}); err == nil || !strings.Contains(err.Error(), "installed from a file") {
		t.Fatal("repository copy installed beside a file copy", err)
	}
	manageTentacle(t, owner, "remove", id, nil)
	waitTentacle(t, func() bool { return len(owner.Snapshot().Entries) == 0 })
	if err := owner.Manage(context.Background(), tentacle.ManagementRequest{Action: "install", ID: "echo", URL: repository.URL, ReviewedRevision: repository.Revision}); err != nil {
		t.Fatal(err)
	}
	waitManagedState(t, owner, tentacle.PackageID(repository, "echo"), "disabled")
	if err := fileInstall("file-install-enable", digest); err == nil || !strings.Contains(err.Error(), "installed from a repository") {
		t.Fatal("file copy installed beside a repository copy", err)
	}
	// The lifecycle owner enforces the same rule at commit time, for a request
	// that raced past the early checks.
	repositoryEntry := owner.Snapshot().Entries[0].Entry
	fileEntry := repositoryEntry
	fileEntry.ID, fileEntry.Repository, fileEntry.RepositoryID, fileEntry.RepositoryRevision = id, "", "", ""
	if _, err := changeTentacleEntries([]tentacle.Entry{repositoryEntry}, tentacle.ManagementRequest{Action: "add", ID: id, Entry: &fileEntry}); err == nil || !strings.Contains(err.Error(), "another source") {
		t.Fatal("commit accepted a second source", err)
	}
}
