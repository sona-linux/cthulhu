// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package xorg

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
)

func TestNativeApplicationShortcutScope(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("private X11 required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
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
	json.Unmarshal(scanner.Bytes(), &info)
	listener := NewCommands([]string{"Insert"}, input.DesktopKeyboardLayout)
	bindings := []input.BindingOverride{
		{Layout: input.DesktopKeyboardLayout, Scope: "global", Application: "example-app", Command: "tentacle/test/dismiss", Keys: []string{"Ctrl+D"}},
		{Layout: input.DesktopKeyboardLayout, Scope: "global", Application: "example-app", Command: "tentacle/test/scroll", Keys: []string{"Shift+Up"}},
	}
	bindings = append(bindings, input.BindingOverride{Layout: input.DesktopKeyboardLayout, Scope: "global", Application: "example-app", Command: "tentacle/test/example", Keys: []string{"Shift+1"}})
	for _, binding := range append([]input.BindingOverride(nil), bindings...) {
		binding.Layout = input.LaptopKeyboardLayout
		bindings = append(bindings, binding)
	}
	if err := listener.SetTentacleBindings(ctx, bindings); err != nil {
		t.Fatal(err)
	}
	if err := listener.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer listener.Stop(context.Background())
	if got := len(listener.TentacleBindings()); got != 6 {
		t.Fatalf("registered %d of 6 example bindings", got)
	}
	send := func(key string) {
		t.Helper()
		if err := exec.CommandContext(ctx, "xdotool", "key", key).Run(); err != nil {
			t.Fatal(err)
		}
	}
	receive := func(want input.Command) {
		t.Helper()
		select {
		case event := <-listener.Commands():
			if event.Command != want {
				t.Fatalf("got %s want %s", event.Command, want)
			}
		case err := <-listener.Failures():
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal("missing command", want)
		}
	}
	setClass := func(value string) {
		t.Helper()
		in.Write([]byte(value + "\n"))
		if !scanner.Scan() {
			t.Fatal("class update")
		}
	}
	send("ctrl+d")
	receive("tentacle/test/dismiss")
	setClass("other")
	send("ctrl+d")
	if err := listener.SetTentacleBindings(ctx, bindings); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-listener.Commands():
		t.Fatalf("command outside application: %+v", event)
	default:
	}
	in.Write([]byte("events\n"))
	if !scanner.Scan() {
		t.Fatal("events")
	}
	var report struct {
		Keys []struct {
			Symbol  uint32
			Pressed bool
		}
	}
	if err := json.Unmarshal(scanner.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, key := range report.Keys {
		if key.Symbol == 'd' && key.Pressed {
			seen = true
		}
	}
	if !seen {
		t.Fatal("non-application Ctrl+D was swallowed")
	}
	setClass("example-app")
	if err := listener.SetOCRContext(ctx, info.Window, false); err != nil {
		t.Fatal(err)
	}
	send("shift+Up")
	receive("tentacle/test/scroll")
	setClass("other")
	send("shift+Up")
	receive(input.OCRPreviousLine)
	if err := listener.SetOCRReview(ctx, false); err != nil {
		t.Fatal(err)
	}
	listener.SetBrowseNavigation(true)
	if err := listener.SetTentacleBindings(ctx, bindings); err != nil {
		t.Fatal(err)
	}
	send("shift+1")
	receive(input.DocumentPreviousHeadingAtLevel1)
	listener.SetNativeButtonFocus(true)
	bindings = append(bindings, input.BindingOverride{Layout: input.DesktopKeyboardLayout, Scope: "global", Application: "example-app", Command: "tentacle/test/enter", Keys: []string{"Return"}})
	if err := listener.SetTentacleBindings(ctx, bindings); err != nil {
		t.Fatal(err)
	}
	send("Return")
	if err := listener.SetTentacleBindings(ctx, bindings); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-listener.Commands():
		t.Fatalf("native-button Return should pass through: %+v", event)
	default:
	}
	listener.SetBrowseNavigation(false)
	if err := listener.SetTentacleBindings(ctx, bindings); err != nil {
		t.Fatal(err)
	}
	in.Write([]byte("grab-client\n"))
	if !scanner.Scan() {
		t.Fatal("client shortcut owner did not start")
	}
	setClass("example-app")
	for listener.ApplicationBindingsAvailable() {
		select {
		case err := <-listener.Failures():
			t.Fatal("optional application conflict stopped the reader", err)
		case <-ctx.Done():
			t.Fatal("conflict not detected")
		case <-time.After(time.Millisecond):
		}
	}
	send("Insert+q")
	receive(input.Quit)

	in.Write([]byte("ungrab-client\n"))
	if !scanner.Scan() {
		t.Fatal("client release failed")
	}
	setClass("other")
	if err := listener.SetTentacleBindings(ctx, bindings); err != nil {
		t.Fatal(err)
	}
	setClass("example-app")
	if err := listener.SetTentacleBindings(ctx, bindings); err != nil {
		t.Fatal(err)
	}
	for !listener.ApplicationBindingsAvailable() {
		select {
		case <-ctx.Done():
			t.Fatal("application shortcuts did not recover")
		case <-time.After(time.Millisecond):
		}
	}
	listener.SetCommandGrabs(false)
	for listener.commandsApplied.Load() {
		select {
		case <-ctx.Done():
			t.Fatal("command suspension failed")
		case <-time.After(time.Millisecond):
		}
	}
	in.Write([]byte("grab-client\n"))
	if !scanner.Scan() {
		t.Fatal("client conflict setup failed")
	}
	listener.SetCommandGrabs(true)
	for listener.ApplicationBindingsAvailable() {
		select {
		case err := <-listener.Failures():
			t.Fatal("optional re-enable conflict stopped reader", err)
		case <-ctx.Done():
			t.Fatal("re-enable conflict not detected")
		case <-time.After(time.Millisecond):
		}
	}
	send("Insert+q")
	receive(input.Quit)
	if err := listener.SetOCRContext(ctx, info.Window, false); err != nil {
		t.Fatal(err)
	}
	in.Write([]byte("focus-other\n"))
	if !scanner.Scan() {
		t.Fatal("focus transition failed")
	}
	for listener.OCRReviewEnabled() {
		select {
		case err := <-listener.Failures():
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal("application refresh replaced OCR source anchor")
		case <-time.After(time.Millisecond):
		}
	}
	receive(input.OCRDismiss)
	send("Up")
	send("Escape")
	if err := listener.SetTentacleBindings(ctx, bindings); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-listener.Commands():
		t.Fatalf("OCR key leaked after focus change: %+v", event)
	default:
	}

	unsupported := input.BindingOverride{Layout: input.DesktopKeyboardLayout, Scope: "global", Application: "other", Command: "tentacle/test/unsupported", Keys: []string{"~"}}
	if err := listener.SetTentacleBindings(ctx, append(bindings, unsupported)); err != nil {
		t.Fatal("optional unsupported symbol broke core input", err)
	}
	for listener.ApplicationBindingsAvailable() {
		select {
		case err := <-listener.Failures():
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal("unsupported application symbol not disabled")
		case <-time.After(time.Millisecond):
		}
	}
	send("Insert+q")
	receive(input.Quit)

}

func TestNativeApplicationDoesNotReserveRootShortcut(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("private X11 required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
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
	json.Unmarshal(scanner.Bytes(), &info)
	listener := NewCommands([]string{"Insert"}, input.DesktopKeyboardLayout)
	bindings := []input.BindingOverride{
		{Layout: input.DesktopKeyboardLayout, Scope: "global", Application: "example-app", Command: "tentacle/test/dismiss", Keys: []string{"Ctrl+D"}},
		{Layout: input.DesktopKeyboardLayout, Scope: "global", Application: "example-app", Command: "tentacle/test/scroll", Keys: []string{"Shift+Up"}},
	}
	in.Write([]byte("grab-root\n"))
	if !scanner.Scan() {
		t.Fatal("root shortcut owner did not start")
	}
	if err := listener.SetTentacleBindings(ctx, bindings); err != nil {
		t.Fatal(err)
	}
	if err := listener.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer listener.Stop(context.Background())

	in.Write([]byte("destroy\n"))
	if !scanner.Scan() {
		t.Fatal("client destroy failed")
	}
	if err := listener.SetTentacleBindings(ctx, bindings); err != nil {
		t.Fatal("client destruction broke core grabs", err)
	}
	if err := exec.CommandContext(ctx, "xdotool", "key", "Insert+q").Run(); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-listener.Commands():
		if event.Command != input.Quit {
			t.Fatal(event)
		}
	case err := <-listener.Failures():
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal("core shortcut lost after client destruction")
	}

}
