// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package xorg

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"image"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

func TestNativeAssistantPointer(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("private X11 required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	fixture := exec.CommandContext(ctx, "/usr/bin/python3", "-u", "../../../tests/application_fixture.py")
	in, _ := fixture.StdinPipe()
	out, _ := fixture.StdoutPipe()
	fixture.Stderr = os.Stderr
	if err := fixture.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { in.Close(); fixture.Wait() }()
	scanner := bufio.NewScanner(out)
	if !scanner.Scan() {
		t.Fatal("fixture startup")
	}
	var info struct{ Window uint64 }
	if err := json.Unmarshal(scanner.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	listener := NewCommands([]string{"Insert"}, 0)
	window, application, bounds, err := listener.AssistantForeground()
	if err != nil || window != info.Window || !strings.EqualFold(application, "example-app") || bounds != image.Rect(20, 20, 260, 160) {
		t.Fatalf("foreground %d %q %v: %v", window, application, bounds, err)
	}
	operation := tentaclewire.RemoteOperation{Lease: strings.Repeat("a", 32), Epoch: 1, Sequence: 1}
	click := tentaclewire.AssistantPointerRequest{RemoteOperation: operation, Action: "click", X: 100, Y: 60}
	if err := listener.AssistantPointer(ctx, click); err != nil {
		t.Fatal(err)
	}
	outside := click
	outside.X, outside.Y = 300, 300
	if err := listener.AssistantPointer(ctx, outside); !errors.Is(err, ErrAssistantOutside) {
		t.Fatal("clicked outside the active window", err)
	}
	in.Write([]byte("events\n"))
	if !scanner.Scan() {
		t.Fatal("events missing")
	}
	var result struct {
		Events []struct {
			Pressed             bool
			Button, X, Y, State int
		}
		Mask int
	}
	if err := json.Unmarshal(scanner.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Events) != 2 || !result.Events[0].Pressed || result.Events[0].Button != 1 || result.Events[0].X != 100 || result.Events[0].Y != 60 || result.Events[1].Pressed || result.Mask&0x700 != 0 {
		t.Fatalf("events %+v", result)
	}
	listener.secure.Store(true)
	if err := listener.AssistantPointer(ctx, click); err == nil {
		t.Fatal("secure input accepted a pointer request")
	}
}
