// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/config"
)

func TestGreeterCopyUsesDestinationHomeAndPreservesSource(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/session-bus")
	directory := t.TempDir()
	source := filepath.Join(directory, "source.toml")
	contents := []byte("[general]\nenableEchoByWord = true\n")
	if err := os.WriteFile(source, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := config.Load(source)
	if err != nil {
		t.Fatal(err)
	}
	account := &user.User{Username: "Username", Uid: strconv.Itoa(os.Geteuid()), HomeDir: filepath.Join(directory, "greeter-home")}
	t.Setenv("XDG_DATA_HOME", filepath.Join(directory, "source-data"))
	var output bytes.Buffer
	if err := copy_greeter_settings(context.Background(), settings, account, &output, &output); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(account.HomeDir, ".local", "share", "cthulhu", "user-settings-go.toml")
	copied, err := config.Load(target)
	if err != nil || !copied.Loaded || copied.ActiveProfile != "greeter" || !copied.EnableEchoByWord {
		t.Fatalf("copied settings = %#v, error %v", copied, err)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("destination mode = %v, error %v", info, err)
	}
	unchanged, err := os.ReadFile(source)
	if err != nil || !bytes.Equal(contents, unchanged) {
		t.Fatalf("source changed: %q, error %v", unchanged, err)
	}
	if !strings.Contains(output.String(), target) {
		t.Fatalf("missing destination confirmation: %q", output.String())
	}
	// A second copy must replace settings without leaving a stale value.
	settings.EnableEchoByWord = false
	if err := copy_greeter_settings(context.Background(), settings, account, &output, &output); err != nil {
		t.Fatal(err)
	}
	copied, err = config.Load(target)
	if err != nil || copied.EnableEchoByWord {
		t.Fatalf("repeated copy retained old settings: %#v, %v", copied, err)
	}
}

func TestGreeterCopyRequestsOnlyDestinationAccountPrivileges(t *testing.T) {
	settings := config.DefaultSettings()
	settings.Path = "/private/source/settings.toml"
	settings.EnableEchoByWord = true
	account := &user.User{Username: "Username"}
	command, err := greeter_copy_command(context.Background(), "/usr/bin/cthulhu", settings, account)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"sudo", "--user", "Username", "--", "/usr/bin/cthulhu", "--greeter", "lightdm", "--greeter-settings-stdin"}
	if !reflect.DeepEqual(command.Args, want) {
		t.Fatalf("copy arguments = %q, want %q", command.Args, want)
	}
	contents, err := io.ReadAll(command.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(t.TempDir(), "snapshot.toml")
	if err := os.WriteFile(snapshot, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	copied, err := config.Load(snapshot)
	if err != nil || copied.ActiveProfile != "greeter" || !copied.EnableEchoByWord {
		t.Fatalf("sudo stdin snapshot = %#v, error %v", copied, err)
	}
}
