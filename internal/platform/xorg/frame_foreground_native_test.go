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

func TestNativeReparentedFrameForeground(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_FRAME_FOREGROUND") != "1" {
		t.Skip("requires private X11 reparented-window fixture")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	fixture := exec.CommandContext(ctx, "/usr/bin/python3", "-u", "../../../tests/x11_frame_fixture.py")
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
		t.Fatal("frame fixture did not start")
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
	for _, test := range []struct {
		action string
		client string
		frame  [4]int
	}{
		{"client", "client", [4]int{0, 0, 1916, 994}},
		{"zero-extents", "client", [4]int{0, 0, 1916, 994}},
		{"stale-extents", "client", [4]int{0, 0, 1916, 994}},
		{"resize", "client", [4]int{0, 0, 1000, 700}},
		{"move", "client", [4]int{-30, 40, 1916, 994}},
		{"border", "client", [4]int{0, 0, 1920, 998}},
		{"i3-frame", "client", [4]int{0, 0, 1916, 994}},
		{"i3-run-dialog", "client", [4]int{0, 24, 1916, 989}},
		{"other", "other", [4]int{2000, 0, 500, 400}},
		{"plain", "plain", [4]int{}},
		{"shared", "shared", [4]int{}},
		{"nested", "nested", [4]int{}},
		{"oversized", "oversized", [4]int{}},
		{"overflow", "overflow", [4]int{}},
		{"empty", "empty", [4]int{}},
		{"client", "client", [4]int{0, 0, 1916, 994}},
	} {
		t.Run(test.action, func(t *testing.T) {
			if _, err := fmt.Fprintln(input, test.action); err != nil {
				t.Fatal(err)
			}
			if !scanner.Scan() || scanner.Text() != "ready" {
				t.Fatal("fixture command failed")
			}
			got := reader.Read()
			wantPID := fixture.Process.Pid
			if test.client == "empty" {
				wantPID = 0
			}
			if !got.Known || got.Window != windows[test.client] || got.PID != wantPID {
				t.Fatalf("foreground identity changed: %+v", got)
			}
			frame := [4]int{got.FrameX, got.FrameY, got.FrameWidth, got.FrameHeight}
			if frame != test.frame {
				t.Fatalf("frame = %v; want %v (foreground: %+v)", frame, test.frame, got)
			}
		})
	}
}
