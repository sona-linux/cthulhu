// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
)

func remoteNativeThread(t *testing.T) {
	t.Helper()
	if os.Getenv("CTHULHU_NATIVE_REMOTE_KEYS") != "1" {
		t.Skip("requires private native_remote_keys.py session")
	}
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	remoteNativeLayout(t, "us")
	t.Cleanup(func() { remoteNativeLayout(t, "us") })
}

func remoteNativeLayout(t *testing.T, layout string) {
	t.Helper()
	// Go cancels t.Context before cleanup; restoring the private keymap still
	// needs its own bounded lifetime after that cancellation.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, "setxkbmap", "-layout", layout).CombinedOutput(); err != nil {
		t.Fatalf("private keymap update: %v: %s", err, output)
	}
}

func remoteNativeState(t *testing.T, action string) {
	t.Helper()
	const script = `import ctypes as C, sys
x = C.CDLL('libX11.so.6')
signatures = {
    'XOpenDisplay': ([C.c_char_p], C.c_void_p),
    'XCloseDisplay': ([C.c_void_p], C.c_int),
    'XSync': ([C.c_void_p, C.c_int], C.c_int),
    'XStringToKeysym': ([C.c_char_p], C.c_ulong),
    'XkbKeysymToModifiers': ([C.c_void_p, C.c_ulong], C.c_uint),
    'XkbLockModifiers': ([C.c_void_p, C.c_uint, C.c_uint, C.c_uint], C.c_int),
    'XkbLockGroup': ([C.c_void_p, C.c_uint, C.c_uint], C.c_int),
}
for name, (arguments, result) in signatures.items():
    function = getattr(x, name)
    function.argtypes, function.restype = arguments, result
display = x.XOpenDisplay(None)
assert display
try:
    action = sys.argv[1]
    if action.startswith('group-'):
        assert x.XkbLockGroup(display, 0x100, int(action[-1]))
    else:
        mask = x.XkbKeysymToModifiers(display, x.XStringToKeysym(b'Num_Lock'))
        assert mask
        assert x.XkbLockModifiers(display, 0x100, mask, mask if action == 'num-on' else 0)
    x.XSync(display, False)
finally:
    x.XCloseDisplay(display)
`
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, "python3", "-c", script, action).CombinedOutput(); err != nil {
		t.Fatalf("private XKB state update: %v: %s", err, output)
	}
}

func remoteNativeTarget(t *testing.T) *remoteKeyTarget {
	t.Helper()
	target, err := openRemoteKeyTarget()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := target.close(); err != nil {
			t.Error(err)
		}
	})
	return target
}

func remoteNativeHeld(t *testing.T, probe *remoteKeyTarget, code uint16, want bool) {
	t.Helper()
	if held, err := probe.backend.Held(code); err != nil || held != want {
		t.Fatalf("native held state = %v, %v; want %v", held, err, want)
	}
}

func TestNativeRemoteKeyTargetOwnedCleanup(t *testing.T) {
	remoteNativeThread(t)
	target, probe := remoteNativeTarget(t), remoteNativeTarget(t)
	codes := map[string]uint16{}
	for _, name := range []string{"Shift_L", "Control_R", "a"} {
		code, err := target.backend.Resolve(name)
		if err != nil {
			t.Fatal(err)
		}
		codes[name] = code
		if err := target.apply(name, true); err != nil {
			t.Fatal(err)
		}
		remoteNativeHeld(t, probe, code, true)
		if err := target.apply(name, true); err != nil {
			t.Fatal("duplicate down lost ownership", err)
		}
	}
	if err := target.apply("a", false); err != nil {
		t.Fatal(err)
	}
	remoteNativeHeld(t, probe, codes["a"], false)
	if err := target.retire(); err != nil {
		t.Fatal(err)
	}
	for _, code := range codes {
		remoteNativeHeld(t, probe, code, false)
	}
	if err := target.apply("a", true); !errors.Is(err, input.ErrRemoteKeyState) {
		t.Fatal("retired native target resumed")
	}
	if err := target.close(); err != nil {
		t.Fatal(err)
	}
	if _, err := target.backend.Resolve("a"); !errors.Is(err, input.ErrRemoteKeyUnavailable) {
		t.Fatal("closed backend admitted a new lookup")
	}
}

func TestNativeRemoteKeyTargetPreservesUnownedKey(t *testing.T) {
	remoteNativeThread(t)
	other, target, probe := remoteNativeTarget(t), remoteNativeTarget(t), remoteNativeTarget(t)
	shift, err := other.backend.Resolve("Shift_L")
	if err != nil {
		t.Fatal(err)
	}
	control, err := target.backend.Resolve("Control_R")
	if err != nil {
		t.Fatal(err)
	}
	if err := other.apply("Shift_L", true); err != nil {
		t.Fatal(err)
	}
	if err := target.apply("Shift_L", false); err != nil {
		t.Fatal(err)
	}
	remoteNativeHeld(t, probe, shift, true)
	if err := target.apply("Control_R", true); err != nil {
		t.Fatal(err)
	}
	if err := target.apply("Shift_L", true); !errors.Is(err, input.ErrRemoteKeyCollision) {
		t.Fatal("already-held target was adopted", err)
	}
	if err := target.retire(); err != nil {
		t.Fatal(err)
	}
	remoteNativeHeld(t, probe, control, false)
	remoteNativeHeld(t, probe, shift, true)
	if err := other.retire(); err != nil {
		t.Fatal(err)
	}
	remoteNativeHeld(t, probe, shift, false)
}

func TestNativeRemoteKeyTargetLayoutChangeKeepsRelease(t *testing.T) {
	remoteNativeThread(t)
	target, probe := remoteNativeTarget(t), remoteNativeTarget(t)
	before, err := target.backend.Resolve("y")
	if err != nil {
		t.Fatal(err)
	}
	if err := target.apply("y", true); err != nil {
		t.Fatal(err)
	}
	remoteNativeLayout(t, "de")
	after, err := target.backend.Resolve("y")
	if err != nil || before == after {
		t.Fatal("fresh XKB snapshot did not observe changed destination layout", err)
	}
	if err := target.apply("y", false); err != nil {
		t.Fatal(err)
	}
	remoteNativeHeld(t, probe, before, false)
	remoteNativeHeld(t, probe, after, false)
	if err := target.apply("y", true); err != nil {
		t.Fatal(err)
	}
	remoteNativeHeld(t, probe, after, true)
	if err := target.retire(); err != nil {
		t.Fatal(err)
	}
	remoteNativeHeld(t, probe, after, false)
}

func TestNativeRemoteKeyTargetLockKeysAreOwnedAndReleased(t *testing.T) {
	for _, name := range []string{"Caps_Lock", "Num_Lock", "Scroll_Lock"} {
		t.Run(name, func(t *testing.T) {
			remoteNativeThread(t)
			target, probe := remoteNativeTarget(t), remoteNativeTarget(t)
			code, err := target.backend.Resolve(name)
			if err != nil {
				t.Skip("lock key absent from this keymap")
			}
			if err := target.apply(name, true); err != nil {
				t.Fatal("lock key refused", err)
			}
			remoteNativeHeld(t, probe, code, true)
			// Retirement releases the held lock key without another toggle.
			if err := target.retire(); err != nil {
				t.Fatal(err)
			}
			remoteNativeHeld(t, probe, code, false)
		})
	}
}

func TestNativeRemoteKeyTargetRejectsUnavailable(t *testing.T) {
	for _, name := range []string{"unknown private name", "semicolon"} {
		t.Run(name, func(t *testing.T) {
			remoteNativeThread(t)
			target, probe := remoteNativeTarget(t), remoteNativeTarget(t)
			shift, err := target.backend.Resolve("Shift_L")
			if err != nil {
				t.Fatal(err)
			}
			if err := target.apply("Shift_L", true); err != nil {
				t.Fatal(err)
			}
			if name == "semicolon" {
				remoteNativeLayout(t, "de") // Semicolon needs Shift on this layout.
			}
			if err := target.apply(name, true); !errors.Is(err, input.ErrRemoteKeyUnavailable) {
				t.Fatal("unsupported key was admitted", err)
			}
			if err := target.retire(); err != nil {
				t.Fatal(err)
			}
			remoteNativeHeld(t, probe, shift, false)
		})
	}
}

func TestNativeRemoteKeyTargetNumLockKeepsRelease(t *testing.T) {
	remoteNativeThread(t)
	target, probe := remoteNativeTarget(t), remoteNativeTarget(t)
	remoteNativeState(t, "num-off")
	t.Cleanup(func() { remoteNativeState(t, "num-off") })
	code, err := target.backend.Resolve("KP_Insert")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.backend.Resolve("KP_0"); !errors.Is(err, input.ErrRemoteKeyUnavailable) {
		t.Fatal("resolver guessed a keypad number with Num Lock off")
	}
	if err := target.apply("KP_Insert", true); err != nil {
		t.Fatal(err)
	}
	remoteNativeState(t, "num-on")
	current, err := target.backend.Resolve("KP_0")
	if err != nil || current != code {
		t.Fatal("fresh resolver did not preserve keypad identity across Num Lock", err)
	}
	if _, err := target.backend.Resolve("KP_Insert"); !errors.Is(err, input.ErrRemoteKeyUnavailable) {
		t.Fatal("resolver guessed keypad navigation with Num Lock on")
	}
	if err := target.apply("KP_Insert", false); err != nil {
		t.Fatal(err)
	}
	remoteNativeHeld(t, probe, code, false)
	if err := target.apply("KP_0", true); err != nil {
		t.Fatal(err)
	}
	remoteNativeHeld(t, probe, code, true)
	if err := target.retire(); err != nil {
		t.Fatal(err)
	}
	remoteNativeHeld(t, probe, code, false)
}

func TestNativeRemoteKeyTargetRejectsInactiveGroup(t *testing.T) {
	remoteNativeThread(t)
	target, probe := remoteNativeTarget(t), remoteNativeTarget(t)
	shift, err := target.backend.Resolve("Shift_L")
	if err != nil {
		t.Fatal(err)
	}
	if err := target.apply("Shift_L", true); err != nil {
		t.Fatal(err)
	}
	remoteNativeLayout(t, "us,de")
	remoteNativeState(t, "group-1")
	t.Cleanup(func() { remoteNativeState(t, "group-0") })
	if err := target.apply("a", true); !errors.Is(err, input.ErrRemoteKeyUnavailable) {
		t.Fatal("unimplemented group policy admitted a key", err)
	}
	if err := target.retire(); err != nil {
		t.Fatal(err)
	}
	remoteNativeHeld(t, probe, shift, false)
}
