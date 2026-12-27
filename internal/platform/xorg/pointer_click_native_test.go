// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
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
	"testing"
	"time"
)

func TestNativePointerClick(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_POINTER_CLICK") != "1" {
		t.Skip("requires private Xorg display")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fixture := exec.CommandContext(ctx, "/usr/bin/python3", "-u", "../../../tests/ocr_click_fixture.py")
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
	read := func(value any) {
		t.Helper()
		if !scanner.Scan() {
			t.Fatal("fixture did not respond")
		}
		if err := json.Unmarshal(scanner.Bytes(), value); err != nil {
			t.Fatal(err)
		}
	}
	type event struct {
		Pressed      bool
		Button, X, Y int
	}
	// expect checks the clicks since the last call and where the pointer rests.
	expect := func(name string, button int, point image.Point) {
		t.Helper()
		if _, err := input.Write([]byte("events\n")); err != nil {
			t.Fatal(err)
		}
		var result struct {
			Events  []event
			Pointer []int
		}
		read(&result)
		var want []event
		if button != 0 {
			want = []event{{true, button, point.X, point.Y}, {false, button, point.X, point.Y}}
		}
		if len(result.Events) != len(want) || result.Pointer[0] != point.X || result.Pointer[1] != point.Y {
			t.Fatalf("%s: %+v", name, result)
		}
		for i := range want {
			if result.Events[i] != want[i] {
				t.Fatalf("%s: %+v", name, result)
			}
		}
	}
	var source struct{ Window uint64 }
	read(&source)
	listener := &CommandListener{}
	inside, outside := image.Pt(60, 60), image.Pt(400, 300)

	for _, step := range []struct {
		name   string
		button int
	}{{"move only", 0}, {"left", 1}, {"right", 3}} {
		if err := listener.ClickItem(ctx, source.Window, source.Window, inside, step.button); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		expect(step.name, step.button, inside)
	}
	if err := listener.ClickPointer(ctx, inside, 3); err != nil {
		t.Fatal(err)
	}
	expect("at the pointer", 3, inside)

	refused := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, ErrPointerUnavailable) {
			t.Fatalf("%s: %v", name, err)
		}
		expect(name, 0, inside)
	}
	refused("pointer moved away", listener.ClickPointer(ctx, image.Pt(61, 60), 1))
	refused("wrong foreground", listener.ClickItem(ctx, source.Window+1, source.Window, inside, 1))
	refused("not over the window", listener.ClickItem(ctx, source.Window, source.Window, outside, 1))
	refused("off screen", listener.ClickItem(ctx, source.Window, source.Window, image.Pt(-1, 60), 1))
	refused("unsupported button", listener.ClickItem(ctx, source.Window, source.Window, inside, 2))
	listener.secure.Store(true)
	refused("secure input", listener.ClickItem(ctx, source.Window, source.Window, inside, 1))
	refused("secure input at the pointer", listener.ClickPointer(ctx, inside, 1))
}
