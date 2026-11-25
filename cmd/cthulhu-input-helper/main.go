// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
	"git.stormux.org/storm/cthulhu/internal/remoteinput"
)

func main() {
	if err := run(); err != nil && !errors.Is(err, context.Canceled) {
		// No key names, epoch, native diagnostics or argument/parser excerpts.
		fmt.Fprintln(os.Stderr, "Remote input helper failed")
		os.Exit(1)
	}
}

func run() error {
	// The helper takes no arguments: the lease epoch arrives as the
	// first frame over the private control pipe, never in argv where
	// /proc/<pid>/cmdline would expose it to every local process.
	if len(os.Args) != 1 {
		return remoteinput.ErrProtocol
	}
	control, err := remoteinput.AdoptPipe(os.Stdin, false)
	if err != nil {
		return err
	}
	defer control.Close()
	output, err := remoteinput.AdoptPipe(os.Stdout, true)
	if err != nil {
		return err
	}
	defer output.Close()
	// Descriptor 3 is a separate, empty lifetime pipe. Its EOF must not wait
	// behind control frames buffered before owner death or cancellation.
	lifetime, err := remoteinput.AdoptPipe(os.NewFile(3, "remote-input-lifetime"), false)
	if err != nil {
		return err
	}
	defer lifetime.Close()
	// Consume the epoch before installing signal handling or opening
	// any native target: until then no keys can be held, so a signal
	// may simply terminate the process, and a missing or malformed
	// Hello fails within one watchdog instead of blocking forever.
	if err := control.SetReadDeadline(time.Now().Add(remoteinput.Watchdog)); err != nil {
		return remoteinput.ErrProtocol
	}
	epoch, err := remoteinput.ReadEpoch(control)
	if err != nil {
		return err
	}
	if err := control.SetReadDeadline(time.Time{}); err != nil {
		return remoteinput.ErrProtocol
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return xorg.ServeRemoteKeyHelper(ctx, epoch, control, lifetime, output)
}
