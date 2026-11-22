// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
)

func TestNativeLocalUIRejectsInjectedApproval(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_REMOTE_INPUT") != "1" {
		t.Skip("requires private Remote input harness")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	probe := exec.CommandContext(ctx, "xev", "-name", "Local approval probe", "-event", "keyboard")
	if err := probe.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = probe.Process.Kill(); _ = probe.Wait() }()
	var window string
	for window == "" {
		data, err := exec.CommandContext(ctx, "xdotool", "search", "--onlyvisible", "--name", "^Local approval probe$").Output()
		if err == nil {
			window = strings.TrimSpace(string(data))
		}
		if ctx.Err() != nil {
			t.Fatal("probe unavailable")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := exec.CommandContext(ctx, "xdotool", "windowfocus", window).Run(); err != nil {
		t.Fatal(err)
	}
	listener := NewCommands([]string{"Insert"}, input.DesktopKeyboardLayout)
	if err := listener.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer listener.Stop(context.Background())
	key := func(args ...string) {
		t.Helper()
		if data, err := exec.CommandContext(ctx, "xdotool", args...).CombinedOutput(); err != nil {
			t.Fatalf("private injection: %v %s", err, data)
		}
	}
	key("keydown", "Return")
	if id, err := listener.BeginLocalUI(ctx); err == nil {
		_ = listener.EndInternalUI(ctx, id)
		t.Fatal("capture admitted pre-held key")
	}
	key("keyup", "Return")
	id, err := listener.BeginLocalUI(ctx)
	if err != nil {
		// The private Xvfb server has no device-backed slave keyboard, only
		// XTEST: BeginLocalUI must fail before grabbing a master no eligible
		// slave can feed, leaving no session. Ordinary forms still work.
		if listener.InternalUISession() != 0 {
			t.Fatal("failed local capture left a session active")
		}
		ordinary, err := listener.BeginInternalUI(ctx)
		if err != nil {
			t.Fatal(err)
		}
		key("key", "Return")
		select {
		case event := <-listener.Commands():
			if event.Command != input.InternalUIKey || event.UISession != ordinary {
				t.Fatal(event)
			}
		case <-ctx.Done():
			t.Fatal("ordinary form stopped receiving keys")
		}
		if err := listener.EndInternalUI(ctx, ordinary); err != nil {
			t.Fatal(err)
		}
		t.Log("no eligible slave keyboard on this server; local capture refused before grabbing")
		return
	}
	// XTEST has send_event=False. Neither navigation, approval, secret entry,
	// clipboard shortcuts nor Escape may enter this local-only form.
	key("key", "Tab", "space", "Return", "a", "ctrl+v", "Insert+space", "Insert+shift+a", "Escape")
	select {
	case event := <-listener.Commands():
		t.Fatalf("injected form command: %+v", event)
	case err := <-listener.Failures():
		t.Fatal(err)
	case <-time.After(150 * time.Millisecond):
	}
	if listener.InternalUISession() != id {
		t.Fatal("injected Escape dismissed local form")
	}
	if err := listener.EndInternalUI(ctx, id); err != nil {
		t.Fatal(err)
	}
	ordinary, err := listener.BeginInternalUI(ctx)
	if err != nil {
		t.Fatal(err)
	}
	key("key", "Return")
	select {
	case event := <-listener.Commands():
		if event.Command != input.InternalUIKey || event.UISession != ordinary {
			t.Fatal(event)
		}
	case <-ctx.Done():
		t.Fatal("ordinary form stopped receiving keys")
	}
	if err := listener.EndInternalUI(ctx, ordinary); err != nil {
		t.Fatal(err)
	}
	// Reopening local capture must not inherit the ordinary form's event path.
	id, err = listener.BeginLocalUI(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := exec.CommandContext(ctx, "xinput", "create-master", "CthulhuProbe").CombinedOutput(); err != nil {
		t.Fatalf("private hierarchy change: %v %s", err, data)
	}
	defer func() {
		data, err := exec.CommandContext(ctx, "xinput", "list", "--id-only", "CthulhuProbe pointer").Output()
		if err == nil {
			if out, err := exec.CommandContext(ctx, "xinput", "remove-master", strings.TrimSpace(string(data))).CombinedOutput(); err != nil {
				t.Errorf("remove private master: %v %s", err, out)
			}
		}
	}()
	select {
	case event := <-listener.Commands():
		if event.Command != input.InternalUIDismiss || event.UISession != id {
			t.Fatal("hierarchy did not retire capture", event)
		}
	case <-ctx.Done():
		t.Fatal("hierarchy change left local capture active")
	}
	if err := listener.EndInternalUI(ctx, id); err != nil {
		t.Fatal(err)
	}
	id, err = listener.BeginLocalUI(ctx)
	if err != nil {
		t.Fatal(err)
	}
	listener.SetSecureInputActive(true)
	for listener.InternalUISession() != 0 {
		if ctx.Err() != nil {
			t.Fatal("secure input did not revoke local capture")
		}
		time.Sleep(time.Millisecond)
	}
	if err := listener.EndInternalUI(ctx, id); err != nil {
		t.Fatal(err)
	}
	t.Log("XTEST rejected by XI2 source identity; genuine hardware approval remains unverified")
}
