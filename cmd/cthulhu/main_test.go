// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version.
//
// This program is distributed in the hope that it will be useful, but WITHOUT
// ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for
// more details.
//
// You should have received a copy of the GNU General Public License along with
// this program. If not, see <https://www.gnu.org/licenses/gpl-3.0.html>.

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/version"
	"git.stormux.org/storm/cthulhu/internal/wine"
)

func TestVersion(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "x11")
	t.Setenv("XDG_SESSION_DESKTOP", "GNOME")
	want := version.Details(atspi.Version(), "x11", "GNOME", wine.InstalledVersion())
	for _, argument := range []string{"--version", "-v"} {
		var stdout bytes.Buffer
		if err := run(context.Background(), []string{argument}, &stdout, &stdout); err != nil {
			t.Fatalf("run %s: %v", argument, err)
		}
		if got := strings.TrimSpace(stdout.String()); got != want {
			t.Fatalf("version output = %q, want %q", got, want)
		}
	}
}

func TestHelp(t *testing.T) {
	var versionOutput bytes.Buffer
	if err := run(context.Background(), []string{"-v"}, &versionOutput, &versionOutput); err != nil {
		t.Fatalf("run -v: %v", err)
	}
	for _, argument := range []string{"-h", "--help"} {
		var stdout bytes.Buffer
		if err := run(context.Background(), []string{argument}, &stdout, &stdout); err != nil {
			t.Fatalf("run %s: %v", argument, err)
		}
		help := stdout.String()
		if strings.Contains(help, "tentacle-guardian") {
			t.Fatal("private guardian exposed in help")
		}
		if !strings.HasPrefix(help, versionOutput.String()+"\nUsage: cthulhu [options]\n\nOptions:\n") ||
			!strings.Contains(help, "-s") || !strings.Contains(help, "-settings") ||
			!strings.Contains(help, "-l\t") || !strings.Contains(help, "laptop layout") ||
			!strings.Contains(help, "-r") || !strings.Contains(help, "-replace") {
			t.Fatalf("help output does not contain expected version, usage, and flags: %q", help)
		}
	}
}

func TestLaptopStartupDoesNotSaveKeyboard(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "settings.toml")
	store, err := config.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	settings := config.DefaultSettings()
	settings.EnableSound = false
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, laptop := range []bool{true, false} {
		logPath := filepath.Join(directory, "startup.log")
		arguments := []string{"--config", path, "--debug-file", logPath,
			"--speech-socket", filepath.Join(directory, "absent.sock")}
		if laptop {
			arguments = append(arguments, "-l")
		}
		var output bytes.Buffer
		err := run(t.Context(), arguments, &output, &output)
		if err == nil || !strings.Contains(err.Error(), "connect to Speech Dispatcher") {
			t.Fatalf("expected isolated startup failure, got %v", err)
		}
		data, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), `"message":"using temporary laptop keyboard layout"`) != laptop {
			t.Fatalf("startup laptop override = %t: %s", laptop, data)
		}
		current, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(current, original) {
			t.Fatalf("startup changed saved profile: %v", err)
		}
	}
}

func TestLaptopCheckConfigDoesNotCreateProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.toml")
	var output bytes.Buffer
	if err := run(t.Context(), []string{"-l", "--check-config", "--config", path}, &output, &output); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("checking built-in defaults created a profile: %v", err)
	}
}

func TestCheckConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "user-settings.toml")
	contents := []byte("[general]\nstartingProfile = [\"Default\", \"default\"]\n[profiles.default]\nspeakDescription = false\n")
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if err := run(
		context.Background(),
		[]string{"--check-config", "--config", path},
		&stdout,
		&stderr,
	); err != nil {
		t.Fatalf("run --check-config: %v", err)
	}
	if got := stdout.String(); !strings.Contains(got, "active profile: default") {
		t.Fatalf("check-config output = %q", got)
	}
	if stderr.Len() != 0 {
		t.Fatalf("logging enabled without --debug-file: %q", stderr.String())
	}
}

func TestUnsupportedGreeterDoesNotStartOrReplaceReader(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/session-bus")
	var output bytes.Buffer
	err := run(context.Background(), []string{"--greeter", "unsupported", "--replace"}, &output, &output)
	if err == nil || !strings.Contains(err.Error(), "unsupported greeter") {
		t.Fatalf("unsupported greeter error = %v", err)
	}
	if output.Len() != 0 {
		t.Fatalf("unexpected output: %q", output.String())
	}
}

func TestCheckVersionedConfig(t *testing.T) {
	for _, test := range []struct {
		name      string
		contents  string
		wantError bool
	}{
		{"current", "schema-version = 3\nactive-profile = 'default'\n[profiles.default.speech]\nenabled = false\n", false},
		{"previous", "schema-version = 2\nactive-profile = 'default'\n[profiles.default.speech.default-voice]\nrate = 50.0\n", false},
		{"future", "schema-version = 4\nactive-profile = 'default'\n[profiles.default]\n", true},
		{"invalid", "schema-version = 2\nactive-profile = 'default'\n[profiles.default.sound]\nvolume = 2.0\n", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.toml")
			if err := os.WriteFile(path, []byte(test.contents), 0o600); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			err := run(context.Background(), []string{"--check-config", "--config", path}, &stdout, &stderr)
			if (err != nil) != test.wantError {
				t.Fatalf("check-config error = %v, want error %v", err, test.wantError)
			}
			if !test.wantError && stdout.String() != "Configuration is valid; active profile: default.\n" {
				t.Fatalf("check-config output = %q", stdout.String())
			}
			if test.wantError && stdout.Len() != 0 {
				t.Fatalf("invalid configuration reported success: %q", stdout.String())
			}
			if stderr.Len() != 0 {
				t.Fatalf("logging enabled without --debug-file: %q", stderr.String())
			}
		})
	}
}

func TestDebugFileCapturesStartupFailureAndAppends(t *testing.T) {
	directory := t.TempDir()
	logPath := filepath.Join(directory, "debug.log")
	configPath := filepath.Join(directory, "settings.toml")
	configContents := []byte("[profiles.default]\nenableSound = false\n")
	if err := os.WriteFile(configPath, configContents, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	for range 2 {
		var stdout, stderr bytes.Buffer
		err := run(context.Background(), []string{
			"--debug-file", logPath, "--append",
			"--config", configPath,
			"--speech-socket", filepath.Join(directory, "absent.sock"),
		}, &stdout, &stderr)
		if err == nil {
			t.Fatal("startup unexpectedly succeeded")
		}
		if !strings.Contains(err.Error(), "connect to Speech Dispatcher") {
			t.Fatalf("startup error = %v", err)
		}
		if stdout.Len() != 0 || stderr.Len() != 0 {
			t.Fatalf("debug-file wrote to terminal: stdout %q, stderr %q", stdout.String(), stderr.String())
		}
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), `"message":"starting Cthulhu"`) != 2 {
		t.Fatalf("previous session was not retained: %s", data)
	}
	if strings.Count(string(data), `"message":"Cthulhu stopped with an error"`) != 2 {
		t.Fatalf("startup failures were not logged: %s", data)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		if record["source"] == nil {
			t.Fatalf("debug-file did not enable sources: %s", line)
		}
		if record["message"] == "starting Cthulhu" {
			build, ok := record["build"].(map[string]any)
			if !ok || build["go_version"] == "" || build["vcs_revision"] == nil || build["vcs_modified"] == nil ||
				record["version"] != version.String() || record["atspi_version"] == nil || record["session_type"] == nil {
				t.Fatalf("startup identity missing: %s", line)
			}
		}
		if record["level"] == "ERROR" {
			message, ok := record["error"].(string)
			if !ok || !strings.Contains(message, "connect to Speech Dispatcher") {
				t.Fatalf("missing actual error: %s", line)
			}
		}
	}
	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("log permissions = %o", info.Mode().Perm())
	}
}

func TestDebugFileOpenFailure(t *testing.T) {
	var output bytes.Buffer
	err := run(context.Background(), []string{"--debug-file", t.TempDir()}, &output, &output)
	if err == nil || !strings.Contains(err.Error(), "open debug log") {
		t.Fatalf("error = %v", err)
	}
}

func TestDebugFileCheckConfig(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "debug.log")
	configPath := filepath.Join(t.TempDir(), "absent.toml")
	var stdout, stderr bytes.Buffer
	if err := run(context.Background(), []string{
		"--check-config", "--config", configPath, "--debug-file", logPath,
	}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "Configuration file not found; built-in defaults are valid.\n" {
		t.Fatalf("check-config output = %q", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("debug-file wrote to terminal: %q", stderr.String())
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var record map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(data), &record); err != nil {
		t.Fatal(err)
	}
	if record["message"] != "starting Cthulhu" || record["source"] == nil {
		t.Fatalf("missing startup diagnostic or source: %s", data)
	}
}

func TestStandaloneDebugFlagRejected(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run(context.Background(), []string{"--debug"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "flag provided but not defined: -debug") {
		t.Fatalf("standalone --debug error = %v", err)
	}
}

func TestAppendRequiresDebugSink(t *testing.T) {
	var output bytes.Buffer
	err := run(context.Background(), []string{"--append"}, &output, &output)
	if err == nil || err.Error() != "--append requires --debug-file or --debug-db" {
		t.Fatalf("error = %v", err)
	}
}

func TestDebugFileAndDBSameFileRejected(t *testing.T) {
	directory := t.TempDir()
	shared := filepath.Join(directory, "debug.out")
	alias := filepath.Dir(shared) + string(filepath.Separator) + "." + string(filepath.Separator) + "debug.out"
	// A dangling symlink and a symlinked parent must alias the absent target.
	dangling := filepath.Join(directory, "debug-link")
	if err := os.Symlink(shared, dangling); err != nil {
		t.Fatal(err)
	}
	linkedDirectory := filepath.Join(directory, "linked")
	if err := os.Symlink(directory, linkedDirectory); err != nil {
		t.Fatal(err)
	}
	for _, arguments := range [][]string{
		{"--debug-file", shared, "--debug-db", shared},
		{"--debug-file", shared, "--debug-db", alias},
		{"--debug-file", dangling, "--debug-db", shared},
		{"--debug-file", filepath.Join(linkedDirectory, "debug.out"), "--debug-db", shared},
	} {
		var output bytes.Buffer
		err := run(context.Background(), arguments, &output, &output)
		if err == nil || !strings.Contains(err.Error(), "must be different files") {
			t.Fatalf("arguments %v: error = %v", arguments, err)
		}
	}
}

func TestDebugFileStartsFresh(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "debug.log")
	configPath := filepath.Join(t.TempDir(), "absent.toml")
	for range 2 {
		var output bytes.Buffer
		if err := run(context.Background(), []string{
			"--check-config", "--config", configPath, "--debug-file", logPath,
		}, &output, &output); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(data), `"message":"starting Cthulhu"`) != 1 {
			t.Fatalf("expected only the current session: %s", data)
		}
	}
}
