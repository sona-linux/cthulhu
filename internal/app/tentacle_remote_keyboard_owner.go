// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"git.stormux.org/storm/cthulhu/internal/remoteinput"
	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

const remoteInputHelperName = "cthulhu-input-helper"

// remote_input_supervisor returns the one Supervisor retained for the reader
// lifetime, so its permanent uncertainty latch survives session replacement.
// A missing helper leaves keyboard injection unavailable rather than failing
// reader or Tentacle startup.
func (runtime *tentacleRuntime) remote_input_supervisor() *remoteinput.Supervisor {
	runtime.mutex.Lock()
	defer runtime.mutex.Unlock()
	if runtime.remoteInput != nil || runtime.remoteInputChecked {
		return runtime.remoteInput
	}
	runtime.remoteInputChecked = true
	path := runtime.remoteInputHelper
	if path == "" {
		executable, err := os.Executable()
		if err != nil {
			return nil
		}
		path = filepath.Join(filepath.Dir(executable), remoteInputHelperName)
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		runtime.logger.Info("remote keyboard helper unavailable", "helper", remoteInputHelperName)
		return nil
	}
	supervisor, err := remoteinput.NewSupervisor(path)
	if err != nil {
		return nil
	}
	runtime.remoteInput = supervisor
	return supervisor
}

// start_remote_keyboard attaches the production incoming-key owner for a
// session installed with keyboard-inject. Like speech, the mailbox exists
// before the child becomes active; a session without the grant or a reader
// without the helper keeps remote.key owner-unavailable. Delivery-time policy
// rechecks lock, handoff suspension and internal reader UI, in addition to the
// worker's lease, grant and deadline checks.
func (runtime *tentacleRuntime) start_remote_keyboard(ctx context.Context, session *tentacle.Session) <-chan struct{} {
	done := make(chan struct{})
	owner := runtime.output
	if owner == nil || owner.gate == nil || runtime.remotePolicy == nil ||
		!slices.Contains(session.RemoteGrants(), "keyboard-inject") {
		close(done)
		return done
	}
	supervisor := runtime.remote_input_supervisor()
	if supervisor == nil {
		close(done)
		return done
	}
	allow := func(delivery tentacle.RemoteKeyDelivery) bool {
		owner.gate.mutex.Lock()
		defer owner.gate.mutex.Unlock()
		return !owner.gate.Locked() && !owner.gate.Suspended() && !owner.gate.InternalUIActive()
	}
	go func() {
		defer close(done)
		err := run_remote_keyboard(ctx, session, supervisor, allow)
		if err == nil || ctx.Err() != nil {
			return
		}
		if errors.Is(err, remoteinput.ErrUncertain) {
			runtime.logger.Warn("remote keyboard cleanup unconfirmed")
			runtime.report("Remote keyboard control stopped and cannot restart until Cthulhu restarts. Check for stuck keys.")
			return
		}
		runtime.report("Remote keyboard control stopped. Connect again to retry.")
	}()
	return done
}
