package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/preferences"
	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

func managedTentacleFixture(t *testing.T, path string, contained bool) (*tentacleRuntime, *tentacleBindingRecorder) {
	t.Helper()
	bindings := &tentacleBindingRecorder{}
	runtime := newTentacleRuntime(slog.New(slog.DiscardHandler), bindings, "", "auto")
	runtime.registry = &tentacle.Registry{Path: path}
	runtime.requests = make(chan tentacleManagementCall, 16)
	// Update state is available, but the scheduler stays off unless a test
	// sets checkNow before Start.
	runtime.updates = newTentacleUpdates(path)
	runtime.updates.checkNow = nil
	if contained {
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		runtime.guardianProgram = []string{executable, "-test.run=^TestManagedTentacleGuardianPeer$", "--", "managed-guardian"}
	}
	if !contained {
		runtime.newManager = func() (*tentacle.Manager, error) { return tentacle.NewManager(tentacle.DefaultLimits(), nil) }
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := runtime.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	return runtime, bindings
}

func manageTentacle(t *testing.T, runtime *tentacleRuntime, action, id string, entry *tentacle.Entry) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := runtime.Manage(ctx, tentacle.ManagementRequest{Action: action, ID: id, Entry: entry}); err != nil {
		t.Fatalf("%s: %v", action, err)
	}
}

func probeEntry(t *testing.T, id, mode string) tentacle.Entry {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return tentacle.Entry{ID: id, Program: []string{executable, "-test.run=^TestTentacleReaderPeer$", "--", "reader-peer", filepath.Join(t.TempDir(), mode)}}
}

func waitManagedState(t *testing.T, runtime *tentacleRuntime, id, state string) {
	t.Helper()
	waitTentacle(t, func() bool {
		for _, status := range runtime.Snapshot().Entries {
			if status.Entry.ID == id {
				return status.State == state
			}
		}
		return false
	})
}

func TestManagedTentaclePersistenceLifecycleAndRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tentacles.toml")
	runtime, bindings := managedTentacleFixture(t, path, false)
	if err := runtime.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := probeEntry(t, "first", "called")
	second := probeEntry(t, "second", "called")
	manageTentacle(t, runtime, "add", first.ID, &first)
	manageTentacle(t, runtime, "add", second.ID, &second)
	if len(bindings.TentacleBindings()) != 0 {
		t.Fatal("adding disabled entries launched them")
	}
	manageTentacle(t, runtime, "enable", first.ID, nil)
	waitManagedState(t, runtime, first.ID, "active")
	firstCommand := bindings.TentacleBindings()[0].Command
	manageTentacle(t, runtime, "enable", first.ID, nil)
	if bindings.TentacleBindings()[0].Command != firstCommand {
		t.Fatal("enable of active entry restarted it")
	}
	manageTentacle(t, runtime, "enable", second.ID, nil)
	waitManagedState(t, runtime, second.ID, "active")
	manageTentacle(t, runtime, "disable", first.ID, nil)
	waitManagedState(t, runtime, first.ID, "disabled")
	waitTentacle(t, func() bool {
		bound := bindings.TentacleBindings()
		return len(bound) > 0 && bound[0].Command != firstCommand
	})
	runtime.Invoke(context.Background(), firstCommand)
	if _, err := os.Stat(first.Program[len(first.Program)-1]); !os.IsNotExist(err) {
		t.Fatal("stale command invoked disabled child")
	}
	secondCommand := bindings.TentacleBindings()[0].Command
	manageTentacle(t, runtime, "retry", second.ID, nil)
	waitManagedState(t, runtime, second.ID, "active")
	if bindings.TentacleBindings()[0].Command == secondCommand {
		t.Fatal("retry reused old session identity")
	}
	loaded, err := (&tentacle.Registry{Path: path}).Load()
	if err != nil || len(loaded) != 2 || loaded[0].Enabled || !loaded[1].Enabled {
		t.Fatalf("persisted state: %v %v", loaded, err)
	}
	runtime.Disable()
	if err := runtime.Manage(context.Background(), tentacle.ManagementRequest{Action: "enable", ID: first.ID}); !errors.Is(err, tentacle.ErrDisabled) {
		t.Fatalf("emergency bypass: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := runtime.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	restarted, _ := managedTentacleFixture(t, path, false)
	if err := restarted.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitManagedState(t, restarted, second.ID, "active")
	waitManagedState(t, restarted, first.ID, "disabled")
	manageTentacle(t, restarted, "remove", first.ID, nil)
	manageTentacle(t, restarted, "remove", second.ID, nil)
	loaded, err = (&tentacle.Registry{Path: path}).Load()
	if err != nil || len(loaded) != 0 {
		t.Fatalf("remove all: %v %v", loaded, err)
	}
	if _, err := os.Stat(second.Program[0]); err != nil {
		t.Fatal("removing configuration deleted the executable")
	}
}

func TestManagedTentacleFailureRetryAndSaveFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tentacles.toml")
	runtime, bindings := managedTentacleFixture(t, path, false)
	if err := runtime.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	entry := probeEntry(t, "probe", "crash")
	entry.Enabled = true
	manageTentacle(t, runtime, "add", entry.ID, &entry)
	waitManagedState(t, runtime, entry.ID, "active")
	runtime.Invoke(context.Background(), bindings.TentacleBindings()[0].Command)
	waitManagedState(t, runtime, entry.ID, "failed")
	if !runtime.Snapshot().Entries[0].Entry.Enabled {
		t.Fatal("failure changed desired enablement")
	}
	manageTentacle(t, runtime, "retry", entry.ID, nil)
	waitManagedState(t, runtime, entry.ID, "active")
	entry.Program[len(entry.Program)-1] = filepath.Join(t.TempDir(), "called")
	entry.Presentation = true
	manageTentacle(t, runtime, "update", entry.ID, &entry)
	waitManagedState(t, runtime, entry.ID, "active")
	if !runtime.Snapshot().Entries[0].Entry.Presentation {
		t.Fatal("grant lost")
	}
	if err := os.WriteFile(path, []byte("version = 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runtime.Manage(context.Background(), tentacle.ManagementRequest{Action: "disable", ID: entry.ID}); err == nil {
		t.Fatal("overwrote external edits")
	}
	if runtime.Snapshot().Entries[0].State != "active" {
		t.Fatal("failed persistence changed runtime")
	}
}

func TestManagedTentacleEmptyAndBrokenRegistryDoNotLaunch(t *testing.T) {
	for _, broken := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "tentacles.toml")
		if broken {
			if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		runtime, _ := managedTentacleFixture(t, path, false)
		runtime.newManager = func() (*tentacle.Manager, error) {
			t.Error("empty/broken registry initialized host")
			return nil, tentacle.ErrUnavailable
		}
		if err := runtime.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		entry := probeEntry(t, "probe", "called")
		err := runtime.Manage(context.Background(), tentacle.ManagementRequest{Action: "add", ID: entry.ID, Entry: &entry})
		if (err != nil) != broken {
			t.Fatalf("broken=%v: %v", broken, err)
		}
		if len(runtime.sessions) != 0 {
			t.Fatal("launched unexpected child")
		}
	}
}

func TestPreferencesTentacleOperationsAreGlobalAndSeparate(t *testing.T) {
	runtime, _ := managedTentacleFixture(t, filepath.Join(t.TempDir(), "tentacles.toml"), false)
	if err := runtime.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), config.DefaultSettings(), nil)
	worker.tentacles = runtime
	entry := probeEntry(t, "probe", "called")
	request := preferences.Request{Tentacle: &tentacle.ManagementRequest{Action: "add", ID: entry.ID, Entry: &entry}}
	worker.editApp = "Example"
	if response := worker.manageTentacle(context.Background(), request); response.Accepted {
		t.Fatal("application preferences added a program")
	}
	worker.editApp = ""
	request.Save = true
	if response := worker.manageTentacle(context.Background(), request); response.Accepted {
		t.Fatal("mixed settings request accepted")
	}
	request.Save = false
	if response := worker.manageTentacle(context.Background(), request); !response.Accepted || response.Tentacles == nil || len(response.Tentacles.Entries) != 1 {
		t.Fatalf("add: %+v", response)
	}
}

func TestManagedTentacleGuardianPeer(t *testing.T) {
	if len(os.Args) < 2 || os.Args[len(os.Args)-1] != "managed-guardian" {
		return
	}
	if err := tentacle.RunSupervisor(context.Background()); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestManagedSupervisedTentacle(t *testing.T) {
	runtime, bindings := managedTentacleFixture(t, filepath.Join(t.TempDir(), "tentacles.toml"), true)
	readerGroup, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		t.Fatal(err)
	}
	runtime.logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	defer func() { t.Logf("final status: %+v", runtime.Snapshot()) }()
	executable, _ := os.Executable()
	runtime.guardianProgram = []string{executable, "-test.run=^TestManagedTentacleGuardianPeer$", "--", "managed-guardian"}
	if binary := os.Getenv("CTHULHU_TENTACLE_GUARDIAN_BINARY"); binary != "" {
		runtime.guardianProgram = []string{binary, "--tentacle-guardian"}
	}
	if err := runtime.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	entry := probeEntry(t, "probe", "called")
	entry.Enabled = true
	manageTentacle(t, runtime, "add", entry.ID, &entry)
	waitManagedState(t, runtime, entry.ID, "active")
	runtime.Invoke(context.Background(), bindings.TentacleBindings()[0].Command)
	marker := entry.Program[len(entry.Program)-1]
	waitTentacle(t, func() bool { _, err := os.Stat(marker); return err == nil })
	membership, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	var aggregateGroup string
	if os.Getenv("CTHULHU_TENTACLE_CGROUP_PARENT") != "" {
		childGroup := filepath.Join("/sys/fs/cgroup", strings.TrimSpace(strings.TrimPrefix(string(membership), "0::")))
		aggregateGroup = filepath.Dir(childGroup)
		for name, want := range map[string]string{"cpu.max": "25000 100000", "memory.max": "268435456", "pids.max": "64"} {
			value, err := os.ReadFile(filepath.Join(childGroup, name))
			if err != nil || strings.TrimSpace(string(value)) != want {
				t.Fatalf("%s: %q %v", name, value, err)
			}
		}
	}
	afterGroup, err := os.ReadFile("/proc/self/cgroup")
	if err != nil || string(readerGroup) != string(afterGroup) {
		t.Fatal("management moved the reader")
	}
	manageTentacle(t, runtime, "disable", entry.ID, nil)
	waitTentacle(t, func() bool { return len(bindings.TentacleBindings()) == 0 })
	manageTentacle(t, runtime, "enable", entry.ID, nil)
	waitManagedState(t, runtime, entry.ID, "active")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := runtime.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if aggregateGroup != "" {
		waitTentacle(t, func() bool { _, err := os.Stat(aggregateGroup); return os.IsNotExist(err) })
	}
}

func TestManagedTentacleCancelledStartupAndConcurrentDisable(t *testing.T) {
	for _, operation := range []string{"cancel", "disable", "remove"} {
		t.Run(operation, func(t *testing.T) {
			registryPath := filepath.Join(t.TempDir(), "tentacles.toml")
			owner, bindings := managedTentacleFixture(t, registryPath, false)
			if err := owner.Start(context.Background()); err != nil {
				t.Fatal(err)
			}
			entry := probeEntry(t, "probe", "stall")
			manageTentacle(t, owner, "add", entry.ID, &entry)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			result := make(chan error, 1)
			go func() { result <- owner.Manage(ctx, tentacle.ManagementRequest{Action: "enable", ID: entry.ID}) }()
			waitManagedState(t, owner, entry.ID, "starting")
			if operation == "cancel" {
				cancel()
			} else {
				manageTentacle(t, owner, operation, entry.ID, nil)
			}
			select {
			case err := <-result:
				if err == nil {
					t.Fatal("cancelled startup reported success")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("startup cancellation did not complete")
			}
			snapshot := owner.Snapshot()
			if operation == "remove" {
				if len(snapshot.Entries) != 0 {
					t.Fatal(snapshot)
				}
			} else if len(snapshot.Entries) != 1 || snapshot.Entries[0].Entry.Enabled {
				t.Fatal(snapshot)
			}
			if len(bindings.TentacleBindings()) != 0 {
				t.Fatal("cancelled startup published bindings")
			}
			disk, err := (&tentacle.Registry{Path: registryPath}).Load()
			if err != nil || len(disk) > 0 && disk[0].Enabled {
				t.Fatalf("cancelled startup remained enabled: %+v %v", disk, err)
			}
		})
	}
}

func TestManagedTentacleEnableRestartsFailedSession(t *testing.T) {
	owner, bindings := managedTentacleFixture(t, filepath.Join(t.TempDir(), "tentacles.toml"), false)
	if err := owner.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	entry := probeEntry(t, "probe", "crash")
	entry.Enabled = true
	manageTentacle(t, owner, "add", entry.ID, &entry)
	command := bindings.TentacleBindings()[0].Command
	owner.Invoke(context.Background(), command)
	waitManagedState(t, owner, entry.ID, "failed")
	manageTentacle(t, owner, "enable", entry.ID, nil)
	status := owner.Snapshot().Entries[0]
	if status.State != "active" || !status.Entry.Enabled || status.Message != "" {
		t.Fatalf("enable reported success without restarting: %+v", status)
	}
	if current := bindings.TentacleBindings(); len(current) != 1 || current[0].Command == command {
		t.Fatalf("enable did not publish a new session: %+v", current)
	}
}

type cancellingTentacleBindings struct {
	*tentacleBindingRecorder
	cancel context.CancelFunc
}

func (bindings *cancellingTentacleBindings) SetTentacleBindings(ctx context.Context, next []input.BindingOverride) error {
	err := bindings.tentacleBindingRecorder.SetTentacleBindings(ctx, next)
	if len(next) > 1 {
		// Cancellation arrives after native grabs succeed, before activation.
		bindings.cancel()
	}
	return err
}

func TestManagedTentacleCancellationDuringBindingsRollsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tentacles.toml")
	owner, bindings := managedTentacleFixture(t, path, false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	owner.input = &cancellingTentacleBindings{tentacleBindingRecorder: bindings, cancel: cancel}
	if err := owner.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	first := probeEntry(t, "first", "called")
	first.Enabled = true
	manageTentacle(t, owner, "add", first.ID, &first)
	firstCommand := bindings.TentacleBindings()[0].Command
	second := probeEntry(t, "second", "called")
	manageTentacle(t, owner, "add", second.ID, &second)
	if err := owner.Manage(ctx, tentacle.ManagementRequest{Action: "enable", ID: second.ID}); err == nil {
		t.Fatal("startup cancelled during binding reported success")
	}
	status := owner.Snapshot().Entries
	if len(status) != 2 || status[0].State != "active" || status[1].Entry.Enabled {
		t.Fatalf("incorrect rollback state: %+v", status)
	}
	if current := bindings.TentacleBindings(); len(current) != 1 || current[0].Command != firstCommand {
		t.Fatalf("rollback did not preserve the first session's bindings: %+v", current)
	}
	disk, err := (&tentacle.Registry{Path: path}).Load()
	if err != nil || len(disk) != 2 || !disk[0].Enabled || disk[1].Enabled {
		t.Fatalf("incorrect persisted rollback: %+v %v", disk, err)
	}
}

// Updating an entry must preserve the user's enabled preference.
func TestUpdatePreservesEnabledState(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		current := tentacle.Entry{ID: "example", Program: []string{"/bin/true"}, Enabled: enabled, Version: "0.1.3"}
		replacement := tentacle.Entry{ID: "example", Program: []string{"/bin/true"}, Enabled: !enabled, Version: "0.1.4"}
		next, err := changeTentacleEntries(
			[]tentacle.Entry{current},
			tentacle.ManagementRequest{
				Action: "update",
				ID:     current.ID,
				Entry:  &replacement,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(next) != 1 || next[0].Enabled != enabled || next[0].Version != "0.1.4" {
			t.Fatalf("enabled=%v: unexpected result: %+v", enabled, next)
		}
	}
}

func TestManagedTentacleConflictConfirmationSwitchesActiveSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tentacles.toml")
	runtime, bindings := managedTentacleFixture(t, path, false)
	if err := runtime.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The older tentacle has no declaration. Either direction still conflicts.
	first := probeEntry(t, "claude", "called")
	second := probeEntry(t, "codex", "called")
	second.Conflicts = []string{"claude"}
	manageTentacle(t, runtime, "add", first.ID, &first)
	manageTentacle(t, runtime, "add", second.ID, &second)
	manageTentacle(t, runtime, "enable", first.ID, nil)
	original := bindings.TentacleBindings()[0].Command
	if err := runtime.Manage(t.Context(), tentacle.ManagementRequest{Action: "enable", ID: second.ID}); err == nil {
		t.Fatal("unconfirmed conflict was accepted")
	}
	waitManagedState(t, runtime, first.ID, "active")
	waitManagedState(t, runtime, second.ID, "disabled")
	if bindings.TentacleBindings()[0].Command != original {
		t.Fatal("declining the switch disturbed the active tentacle")
	}
	for _, pair := range [][2]string{{second.ID, first.ID}, {first.ID, second.ID}} {
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
		err := runtime.Manage(ctx, tentacle.ManagementRequest{Action: "enable", ID: pair[0], DisableConflicts: []string{pair[1]}})
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		waitManagedState(t, runtime, pair[0], "active")
		waitManagedState(t, runtime, pair[1], "disabled")
		if got := bindings.TentacleBindings(); len(got) != 1 {
			t.Fatalf("expected one set of keyboard shortcuts, got %v", got)
		}
		registry := &tentacle.Registry{Path: path}
		entries, err := registry.Load()
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.Enabled != (entry.ID == pair[0]) {
				t.Fatalf("wrong saved enablement: %+v", entries)
			}
		}
	}
}
