// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestTypingSymbol(t *testing.T) {
	for character, want := range map[rune]uint32{'a': 0x61, 'é': 0xe9, '\u200d': 0x0100200d, '🧑': 0x0101f9d1} {
		if got := uint32(typingSymbol(character)); got != want {
			t.Errorf("%q: got %x, want %x", character, got, want)
		}
	}
}

// An application can handle typed keys long after they were sent. The window
// is stopped while the text is typed, so it must still find every character.
func TestNativeTypeTextReachesSlowWindow(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	for _, tool := range []string{"xterm", "xdotool", "xmodmap"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("requires %s", tool)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	received := filepath.Join(t.TempDir(), "received")
	client := exec.CommandContext(ctx, "xterm", "-u8", "-T", "Typing fixture", "-class", "CthulhuTypingFixture",
		"-e", "sh", "-c", `stty -icanon -echo; exec cat > "$1"`, "sh", received)
	client.Env = append(os.Environ(), "LC_ALL=C.UTF-8")
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Process.Kill(); _ = client.Wait() }()
	out, err := exec.CommandContext(ctx, "xdotool", "search", "--sync", "--onlyvisible", "--class", "CthulhuTypingFixture").Output()
	if err != nil {
		t.Fatalf("fixture window: %v", err)
	}
	window := strings.Fields(string(out))[0]
	waitFor := func(what string, ready func() bool) {
		t.Helper()
		for !ready() {
			if ctx.Err() != nil {
				data, _ := os.ReadFile(received)
				t.Fatalf("%s: received %q", what, data)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitFor("fixture command", func() bool { _, err := os.Stat(received); return err == nil })
	if out, err := exec.CommandContext(ctx, "xdotool", "windowfocus", "--sync", window).CombinedOutput(); err != nil {
		t.Fatalf("focus: %v %s", err, out)
	}
	unused := func() int {
		out, err := exec.CommandContext(ctx, "xmodmap", "-pke").Output()
		if err != nil {
			t.Fatalf("keyboard mapping: %v", err)
		}
		count := 0
		for line := range strings.Lines(string(out)) {
			if _, symbols, ok := strings.Cut(line, "="); ok && strings.TrimSpace(symbols) == "" {
				count++
			}
		}
		return count
	}
	before := unused()

	// Typing again at once shares keycodes, so it must not run out of them.
	const text = "🧑‍🚀👩🏽‍🚀"
	const repeats = 8
	if err := client.Process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	for range repeats {
		if err = TypeText(text); err != nil {
			break
		}
	}
	time.Sleep(300 * time.Millisecond)
	if signalErr := client.Process.Signal(syscall.SIGCONT); signalErr != nil {
		t.Fatal(signalErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	waitFor("typed text", func() bool { data, _ := os.ReadFile(received); return string(data) == strings.Repeat(text, repeats) })
	waitFor("keycodes given back", func() bool { return unused() == before })
}
