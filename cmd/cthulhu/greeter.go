// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"

	"git.stormux.org/storm/cthulhu/internal/config"
)

func greeter_account(name string) (*user.User, error) {
	if name != "lightdm" {
		return nil, fmt.Errorf("unsupported greeter %q; supported: lightdm", name)
	}
	account, err := user.Lookup(name)
	if err != nil {
		return nil, fmt.Errorf("find %s greeter account: %w", name, err)
	}
	if account.Uid == "0" || !filepath.IsAbs(account.HomeDir) || account.HomeDir == "/" {
		return nil, fmt.Errorf("%s greeter account needs a non-root UID and an absolute home directory other than /", name)
	}
	return account, nil
}

func copy_greeter_settings(ctx context.Context, settings config.Settings, account *user.User, stdout, stderr io.Writer) error {
	if account.Uid != strconv.Itoa(os.Geteuid()) {
		executable, err := os.Executable()
		if err != nil {
			return fmt.Errorf("find Cthulhu executable: %w", err)
		}
		command, err := greeter_copy_command(ctx, executable, settings, account)
		if err != nil {
			return err
		}
		// sudo reads authentication from the terminal, leaving stdin available
		// for the validated settings. Only the greeter account writes its files.
		fmt.Fprintf(stdout, "Copying settings for %s; sudo authentication may be required.\n", account.Username)
		command.Stdout, command.Stderr = stdout, stderr
		if err := command.Run(); err != nil {
			return fmt.Errorf("copy greeter settings as %s: %w", account.Username, err)
		}
		return nil
	}
	// Deliberately ignore the invoking user's XDG_DATA_HOME. This is the
	// destination account's default, matching an ordinary Cthulhu startup.
	path := filepath.Join(account.HomeDir, ".local", "share", "cthulhu", "user-settings-go.toml")
	if err := config.WriteGreeterSettings(path, settings); err != nil {
		return fmt.Errorf("copy greeter settings: %w", err)
	}
	fmt.Fprintf(stdout, "Copied greeter settings to %s. They take effect when the greeter reader next starts.\n", path)
	return nil
}

func greeter_copy_command(ctx context.Context, executable string, settings config.Settings, account *user.User) (*exec.Cmd, error) {
	contents, err := config.GreeterSettings(settings)
	if err != nil {
		return nil, err
	}
	// Re-enter only the copy path, never the screen reader. Sending the
	// snapshot over stdin avoids exposing the source file to another user.
	command := exec.CommandContext(ctx, "sudo", "--user", account.Username, "--",
		executable, "--greeter", "lightdm", "--greeter-settings-stdin")
	command.Stdin = bytes.NewReader(contents)
	return command, nil
}
