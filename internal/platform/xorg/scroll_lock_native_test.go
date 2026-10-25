// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
)

func TestNativeScrollLockCommandGrabs(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	for _, shared := range []bool{false, true} {
		name := "scroll_only"
		if shared {
			name = "shared_level_shift"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			run := func(program string, args ...string) {
				t.Helper()
				if out, err := exec.CommandContext(ctx, program, args...).CombinedOutput(); err != nil {
					t.Fatalf("%s: %v %s", program, err, out)
				}
			}
			original, err := exec.CommandContext(ctx, "xmodmap", "-pm").Output()
			if err != nil {
				t.Fatal(err)
			}
			var originalSymbols []string
			for _, line := range strings.Split(string(original), "\n") {
				fields := strings.Fields(line)
				if len(fields) > 0 && fields[0] == "mod3" {
					for index := 1; index < len(fields); index += 2 {
						originalSymbols = append(originalSymbols, fields[index])
					}
				}
			}
			defer func() {
				args := []string{"-e", "clear mod3"}
				if len(originalSymbols) > 0 {
					args = append(args, "-e", "add mod3 = "+strings.Join(originalSymbols, " "))
				}
				if out, err := exec.Command("xmodmap", args...).CombinedOutput(); err != nil {
					t.Errorf("restore modifier mapping: %v %s", err, out)
				}
			}()
			mapping := "Scroll_Lock"
			if shared {
				mapping += " ISO_Level5_Shift"
			}
			run("xmodmap", "-e", "clear mod3", "-e", "add mod3 = "+mapping)

			fixture := exec.CommandContext(ctx, "python3", "-u", "../../../tests/ocr_review_fixture.py")
			stdin, err := fixture.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			stdout, err := fixture.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			fixture.Stderr = os.Stderr
			if err := fixture.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { stdin.Close(); fixture.Wait() }()
			scanner := bufio.NewScanner(stdout)
			if !scanner.Scan() {
				t.Fatal("key sink did not start")
			}
			type deliveredKey struct {
				Pressed   bool
				Symbol    uint32
				Modifiers uint16
			}
			action := func(command map[string]string) []deliveredKey {
				t.Helper()
				data, _ := json.Marshal(command)
				if _, err := stdin.Write(append(data, '\n')); err != nil {
					t.Fatal(err)
				}
				if !scanner.Scan() {
					t.Fatal("key sink did not respond")
				}
				var state struct{ Keys []deliveredKey }
				if err := json.Unmarshal(scanner.Bytes(), &state); err != nil {
					t.Fatal(err)
				}
				return state.Keys
			}
			listener := NewCommands([]string{"Insert"}, input.DesktopKeyboardLayout)
			if err := listener.SetKeyBindings(ctx, []input.BindingOverride{{Layout: input.DesktopKeyboardLayout, Scope: "global", Command: input.Preferences, Keys: []string{"Cthulhu+Space", "Cthulhu+Ctrl+Alt+y"}}}); err != nil {
				t.Fatal(err)
			}
			if err := listener.Start(ctx); err != nil {
				t.Fatal(err)
			}
			defer listener.Stop(context.Background())
			command := func(want input.Command) {
				t.Helper()
				select {
				case event := <-listener.Commands():
					if event.Command != want {
						t.Fatalf("command = %s, want %s", event.Command, want)
					}
				case err := <-listener.Failures():
					t.Fatal(err)
				case <-ctx.Done():
					t.Fatalf("missing command %s", want)
				}
				for listener.CommandGrabActive() {
					select {
					case <-ctx.Done():
						t.Fatal("command grab did not release")
					case <-time.After(time.Millisecond):
					}
				}
			}
			press := func(name string) {
				t.Helper()
				action(map[string]string{"action": "key", "name": name})
			}
			press("Scroll_Lock")
			defer exec.Command("xdotool", "key", "Scroll_Lock").Run()
			action(map[string]string{"action": "clear"})
			press("KP_Begin")
			if shared {
				keys := action(map[string]string{"action": "state"})
				if len(keys) != 2 || keys[0].Symbol != 0xff9d || !keys[0].Pressed || keys[1].Pressed || keys[0].Modifiers&32 == 0 {
					t.Fatalf("shared layout modifier was consumed: %+v", keys)
				}
				return
			}
			command(input.ReviewCurrentWord)
			for _, test := range []struct {
				chord string
				want  input.Command
			}{
				{"Insert+space", input.Preferences},
				{"Insert+Control_L+Down", input.ObjectFirstChild},
				{"Insert+Shift_L+v", input.PresentVersion},
				{"Insert+Control_L+Alt_L+y", input.Preferences},
			} {
				run("xdotool", "key", test.chord)
				command(test.want)
			}
			if keys := action(map[string]string{"action": "state"}); len(keys) != 0 {
				t.Fatalf("reader commands leaked: %+v", keys)
			}
			press("Num_Lock")
			defer exec.Command("xdotool", "key", "Num_Lock").Run()
			action(map[string]string{"action": "clear"})
			press("KP_Begin")
			keys := action(map[string]string{"action": "state"})
			if len(keys) != 2 || keys[0].Symbol != 0xff9d || !keys[0].Pressed || keys[1].Pressed || keys[0].Modifiers&16 == 0 {
				t.Fatalf("NumLock typing was consumed: %+v", keys)
			}
			select {
			case got := <-listener.Commands():
				t.Fatalf("unbound key dispatched: %+v", got)
			default:
			}
		})
	}
}
