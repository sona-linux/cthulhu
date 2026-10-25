// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"git.stormux.org/storm/cthulhu/internal/remote"
	"git.stormux.org/storm/cthulhu/internal/sessionbus"
	"github.com/godbus/dbus/v5"
)

const replaceWait = 8 * time.Second

// replaceRunning identifies the active Go reader through its private session
// bus name. It never signals a process merely because its name matches.
func replaceRunning(ctx context.Context) error {
	// Match the reader's service discovery without rewriting the environment.
	// Other discovery paths can select another bus when the address is unset.
	connection, err := sessionbus.Connect(nil, "replacement")
	if err != nil {
		return fmt.Errorf("connect to session bus: %w", err)
	}
	defer connection.Close()
	owner, err := busNameOwner(ctx, connection)
	if err != nil || owner == "" {
		return err
	}
	var pid uint32
	if err := connection.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixProcessID", 0, owner).Store(&pid); err != nil {
		return fmt.Errorf("get running reader PID: %w", err)
	}
	var uid uint32
	if err := connection.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixUser", 0, owner).Store(&uid); err != nil {
		return fmt.Errorf("get running reader UID: %w", err)
	}
	if uid != uint32(os.Getuid()) || pid == 0 || int(pid) == os.Getpid() {
		return errors.New("running reader has an unexpected owner or PID")
	}
	if err := verifyReaderExecutable(int(pid)); err != nil {
		return err
	}
	_, started, err := processIdentity(int(pid))
	if err != nil {
		return fmt.Errorf("inspect running reader identity: %w", err)
	}
	if current, err := busNameOwner(ctx, connection); err != nil || current != owner {
		return fmt.Errorf("running reader changed before replacement: %w", err)
	}
	if err := syscall.Kill(int(pid), syscall.SIGTERM); err != nil {
		return fmt.Errorf("stop running reader: %w", err)
	}
	if err := waitForProcessExit(ctx, int(pid), started, replaceWait); err == nil {
		return nil
	} else if !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	// The old reader did not finish shutdown. Verify the PID still belongs to
	// a reader before forcing it down.
	if _, currentStart, err := processIdentity(int(pid)); errors.Is(err, os.ErrNotExist) || err == nil && currentStart != started {
		return nil
	} else if err != nil {
		return err
	}
	if err := verifyReaderExecutable(int(pid)); err != nil {
		return err
	}
	if err := syscall.Kill(int(pid), syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("force stop running reader: %w", err)
	}
	return waitForProcessExit(ctx, int(pid), started, 2*time.Second)
}

func waitForProcessExit(ctx context.Context, pid int, started string, timeout time.Duration) error {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		state, currentStart, err := processIdentity(pid)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("inspect running reader state: %w", err)
		}
		if state == "Z" || currentStart != started {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return context.DeadlineExceeded
		case <-ticker.C:
		}
	}
}

func processIdentity(pid int) (state, started string, err error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", "", err
	}
	closing := strings.LastIndexByte(string(data), ')')
	if closing < 0 {
		return "", "", errors.New("invalid process status")
	}
	fields := strings.Fields(string(data[closing+1:]))
	if len(fields) <= 19 {
		return "", "", errors.New("incomplete process status")
	}
	return fields[0], fields[19], nil
}

func busNameOwner(ctx context.Context, connection *dbus.Conn) (string, error) {
	var owner string
	err := connection.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, remote.BusName).Store(&owner)
	if err == nil {
		return owner, nil
	}
	var busError dbus.Error
	if errors.As(err, &busError) && busError.Name == "org.freedesktop.DBus.Error.NameHasNoOwner" {
		return "", nil
	}
	return "", fmt.Errorf("query running reader: %w", err)
}

func verifyReaderExecutable(pid int) error {
	running, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return fmt.Errorf("inspect running reader: %w", err)
	}
	current, err := os.Executable()
	if err != nil {
		return fmt.Errorf("inspect current reader: %w", err)
	}
	running = strings.TrimSuffix(running, " (deleted)")
	if filepath.Base(running) != filepath.Base(current) {
		return fmt.Errorf("D-Bus owner is %q, not %q", running, filepath.Base(current))
	}
	return nil
}
