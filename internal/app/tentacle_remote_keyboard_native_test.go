// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/remoteinput"
)

// The private Python supervisor kills/stops this entire reader-side process,
// leaving its independently grouped helper alive to retire native keys. This
// uses the actual SDK, host, mailbox worker and Supervisor, not a fake writer.
func TestNativeRemoteKeyboardOwnerProcess(t *testing.T) {
	ready := os.Getenv("CTHULHU_REMOTE_OWNER_READY")
	if os.Getenv("CTHULHU_NATIVE_REMOTE_KEYS") != "1" || ready == "" {
		t.Skip("requires private native_remote_keys.py crash supervisor")
	}
	f := keyboard_owner_fixture(t, func(f *keyboardOwnerFixture) {
		var err error
		f.supervisor, err = remoteinput.NewSupervisor(os.Getenv("CTHULHU_REMOTE_INPUT_HELPER"))
		if err != nil {
			t.Fatal(err)
		}
	})
	lease := f.open(t, "keyboard-inject")
	f.key(t, lease, 1, "Shift_L", true)
	f.key(t, lease, 2, "Control_R", true)
	f.wait(t, func() bool { return keyboard_owner_native_state(t) == "110" })
	if err := os.WriteFile(ready, []byte("ready\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// After SIGSTOP/watchdog expiry the parent resumes us and requests checks.
	// SIGKILL never reaches this path or the fixture's orderly cleanup.
	var command [1]byte
	if n, err := os.Stdin.Read(command[:]); err != nil || n != 1 || command[0] != 'c' {
		t.Fatal("crash supervisor command missing", err)
	}
	select {
	case err := <-f.result:
		f.result <- err // Preserve the fixture cleanup's join signal.
		if !errors.Is(err, remoteinput.ErrUncertain) {
			t.Fatal("watchdog helper exit did not retain cleanup uncertainty", err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("resumed owner did not retire its failed helper")
	}
	if f.session.OutputContext().Err() == nil {
		t.Fatal("resumed owner retained an accepting mailbox")
	}
	if _, err := f.supervisor.Start(t.Context(), lease.Epoch+1); !errors.Is(err, remoteinput.ErrUnavailable) {
		t.Fatal("resumed owner replaced an unconfirmed helper", err)
	}
	if state := keyboard_owner_native_state(t); state != "000" {
		t.Fatal("resumed owner restored retired key state", state)
	}
}

func keyboard_owner_native_state(t *testing.T) string {
	t.Helper()
	// Query from a separate connection. No key injection or keymap changes
	// occur in this probe; the actual source-built helper owns all effects.
	const script = `import ctypes as C
x = C.CDLL('libX11.so.6')
x.XOpenDisplay.argtypes, x.XOpenDisplay.restype = [C.c_char_p], C.c_void_p
x.XStringToKeysym.argtypes, x.XStringToKeysym.restype = [C.c_char_p], C.c_ulong
x.XKeysymToKeycode.argtypes, x.XKeysymToKeycode.restype = [C.c_void_p, C.c_ulong], C.c_ubyte
x.XQueryKeymap.argtypes = [C.c_void_p, C.c_void_p]
x.XCloseDisplay.argtypes = [C.c_void_p]
d = x.XOpenDisplay(None)
assert d
try:
    keys = (C.c_ubyte * 32)()
    assert x.XQueryKeymap(d, keys)
    for name in (b'Shift_L', b'Control_R', b'a'):
        code = x.XKeysymToKeycode(d, x.XStringToKeysym(name))
        assert code
        print(int(bool(keys[code // 8] & (1 << (code % 8)))), end='')
finally:
    x.XCloseDisplay(d)
`
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "python3", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("private X key-state query failed: %v: %s", err, output)
	}
	return string(output)
}

func TestNativeRemoteKeyboardOwner(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_REMOTE_KEYS") != "1" {
		t.Skip("requires private native_remote_keys.py session")
	}
	for _, reason := range []string{"policy", "disconnect", "disable", "owner-stop", "replace"} {
		t.Run(reason, func(t *testing.T) {
			f := keyboard_owner_fixture(t, func(f *keyboardOwnerFixture) {
				var err error
				f.supervisor, err = remoteinput.NewSupervisor(os.Getenv("CTHULHU_REMOTE_INPUT_HELPER"))
				if err != nil {
					t.Fatal(err)
				}
			})
			if state := keyboard_owner_native_state(t); state != "000" {
				t.Fatal("private server already holds test keys", state)
			}
			lease := f.open(t, "keyboard-inject")
			f.key(t, lease, 1, "Shift_L", true)
			f.key(t, lease, 2, "Control_R", true)
			f.wait(t, func() bool { return keyboard_owner_native_state(t) == "110" })
			switch reason {
			case "policy":
				f.policy.SetAvailable(false)
				f.policy.SetAvailable(true)
			case "disconnect":
				keyboard_owner_invoke(t, f.session, "rpc", map[string]any{"Method": "remote.close", "Params": map[string]any{"lease": lease.Lease, "epoch": lease.Epoch, "sequence": 3}})
			case "disable":
				f.session.Disable()
			case "owner-stop":
				f.cancel()
			case "replace":
				fresh := f.open(t, "keyboard-inject")
				f.key(t, fresh, 1, "a", true)
				// Fresh input cannot overtake old native releases/process exit.
				f.wait(t, func() bool { return keyboard_owner_native_state(t) == "001" })
				f.session.RevokeRemote()
			}
			f.wait(t, func() bool { return keyboard_owner_native_state(t) == "000" })
		})
	}
}
