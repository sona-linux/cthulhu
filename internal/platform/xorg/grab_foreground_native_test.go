// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"
)

func TestNativeInputOnlyGrabForeground(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_GRAB_FOREGROUND") != "1" {
		t.Skip("requires private X11 window-group fixture")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	fixture := exec.CommandContext(ctx, "/usr/bin/python3", "-u", "../../../tests/x11_grab_fixture.py")
	input, err := fixture.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := fixture.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	fixture.Stderr = os.Stderr
	if err := fixture.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { input.Close(); fixture.Wait() }()
	scanner := bufio.NewScanner(output)
	if !scanner.Scan() {
		t.Fatal("window fixture did not start")
	}
	var windows map[string]uint64
	if err := json.Unmarshal(scanner.Bytes(), &windows); err != nil {
		t.Fatal(err)
	}
	reader := OpenForegroundReader()
	if reader == nil {
		t.Fatal("private X11 connection unavailable")
	}
	defer reader.Close()
	for _, test := range []struct{ action, want string }{
		{"popup", "owner"},
		{"hidden", "grab"},
		{"other-group", "grab"},
		{"other-pid", "grab"},
		{"ordinary-window", "grab"},
		{"no-owner", "grab"},
		{"foreign-owner", "grab"},
		{"input-output-focus", "other"},
		{"ewmh", "other"},
		{"popup", "owner"},
	} {
		t.Run(test.action, func(t *testing.T) {
			if _, err := fmt.Fprintln(input, test.action); err != nil {
				t.Fatal(err)
			}
			if !scanner.Scan() || scanner.Text() != "ready" {
				t.Fatal("fixture command failed")
			}
			got := reader.Read()
			if !got.Known || got.Window != windows[test.want] || got.PID != fixture.Process.Pid {
				t.Fatalf("foreground = %+v; want %s owned by PID %d", got, test.want, fixture.Process.Pid)
			}
			if test.want == "owner" && (got.X != 20 || got.Y != 30 || got.Width != 600 || got.Height != 400) {
				t.Fatalf("grab did not retain transient owner's bounds: %+v", got)
			}
		})
	}
}
