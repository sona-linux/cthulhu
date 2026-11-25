package xorg

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
)

func TestNativeCommandBypass(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	for _, layout := range []input.KeyboardLayout{input.DesktopKeyboardLayout, input.LaptopKeyboardLayout} {
		for _, modifier := range []string{"Insert", "KP_Insert", "Caps_Lock"} {
			t.Run(string(rune('0'+layout))+"/"+modifier, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				previousFocus, err := exec.CommandContext(ctx, "xdotool", "getwindowfocus").Output()
				if err != nil {
					t.Fatal(err)
				}
				defer exec.Command("xdotool", "windowfocus", strings.TrimSpace(string(previousFocus))).Run()
				probe := exec.CommandContext(ctx, "stdbuf", "-oL", "xev", "-name", "Cthulhu Bypass Probe", "-event", "keyboard")
				out, err := probe.StdoutPipe()
				if err != nil {
					t.Fatal(err)
				}
				if err := probe.Start(); err != nil {
					t.Fatal(err)
				}
				defer func() { probe.Process.Kill(); probe.Wait() }()
				seen := make(chan string, 512)
				go func() {
					scanner := bufio.NewScanner(out)
					for scanner.Scan() {
						if line := scanner.Text(); strings.Contains(line, "keysym") {
							select {
							case seen <- line:
							case <-ctx.Done():
								return
							}
						}
					}
				}()
				key := func(args ...string) {
					t.Helper()
					if out, err := exec.CommandContext(ctx, "xdotool", args...).CombinedOutput(); err != nil {
						t.Fatalf("xdotool %v: %v %s", args, err, out)
					}
				}
				window := ""
				for window == "" {
					out, _ := exec.CommandContext(ctx, "xdotool", "search", "--onlyvisible", "--name", "^Cthulhu Bypass Probe$").Output()
					window = strings.TrimSpace(string(out))
					if ctx.Err() != nil {
						t.Fatal(ctx.Err())
					}
				}
				key("windowfocus", window)
				listener := NewCommands([]string{modifier}, layout)
				if err := listener.Start(ctx); err != nil {
					t.Fatal(err)
				}
				defer listener.Stop(context.Background())
				wait := func(check func() bool) {
					t.Helper()
					for !check() {
						select {
						case err := <-listener.Failures():
							t.Fatal(err)
						case <-ctx.Done():
							t.Fatal(ctx.Err())
						case <-time.After(time.Millisecond):
						}
					}
				}
				next := func(want input.Command) {
					t.Helper()
					select {
					case event := <-listener.Commands():
						if event.Command != want {
							t.Fatalf("command = %s, want %s", event.Command, want)
						}
					case err := <-listener.Failures():
						t.Fatal(err)
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
				}
				listener.SetBrowseNavigation(true)
				wait(listener.BrowseNavigationEnabled)
				key("keydown", modifier, "keydown", "z")
				next(input.ToggleCommandBypass)
				listener.SetCommandBypass(true)
				// A binding update acknowledges only after the complete chord.
				applied := make(chan error, 1)
				go func() { applied <- listener.SetKeyBindings(ctx, nil) }()
				select {
				case err := <-applied:
					t.Fatalf("update applied with chord held: %v", err)
				case <-time.After(25 * time.Millisecond):
				}
				key("keyup", modifier, "keyup", "z")
				if err := <-applied; err != nil {
					t.Fatal(err)
				}
				wait(listener.CommandBypassEnabled)
				if listener.BrowseNavigationEnabled() {
					t.Fatal("browse navigation survived bypass")
				}
				key("key", "h", "Down", "KP_Begin")
				key("keydown", modifier, "key", "s", "keyup", modifier)
				key("key", "F12")
				counts := map[string]int{}
				for counts["F12"] < 2 {
					select {
					case line := <-seen:
						for _, name := range []string{"h", "Down", "KP_Begin", modifier, "s", "F12", "z"} {
							if strings.Contains(strings.ToLower(line), strings.ToLower(", "+name+")")) {
								counts[name]++
							}
						}
					case <-ctx.Done():
						t.Fatalf("application events = %v: %v", counts, ctx.Err())
					}
				}
				for _, name := range []string{"h", "Down", "KP_Begin", modifier, "s"} {
					if counts[name] != 2 {
						t.Fatalf("application events = %v; want one press/release for %s", counts, name)
					}
				}
				if counts["z"] != 0 {
					t.Fatal("bypass toggle leaked to application")
				}
				select {
				case event := <-listener.Commands():
					t.Fatalf("command escaped bypass: %s", event.Command)
				default:
				}
				// Caps Lock's native action is restored by the replayed chord.
				if modifier == "Caps_Lock" {
					select {
					case state := <-listener.LockStates():
						if state.Name != "Caps Lock" || !state.Locked {
							t.Fatalf("lock = %+v", state)
						}
					case <-ctx.Done():
						t.Fatal("Caps Lock did not toggle during bypass")
					}
					key("key", "Caps_Lock")
					select {
					case state := <-listener.LockStates():
						if state.Locked {
							t.Fatal("Caps Lock did not unlock during bypass")
						}
					case <-ctx.Done():
						t.Fatal("missing Caps Lock unlock")
					}
				}
				// A secure-input reset must not restore full routing while
				// bypass keeps only the bypass-toggle native grab: a non-toggle
				// command chord after secure input clears is replayed to the
				// application, not dispatched owner-side.
				listener.SetSecureInputActive(true)
				wait(func() bool { return !listener.commandsApplied.Load() })
				listener.SetSecureInputActive(false)
				wait(func() bool { return listener.CommandGrabsEnabled() && listener.CommandBypassEnabled() })
				key("keydown", modifier, "key", "s", "keyup", modifier)
				key("key", "F12")
				postSecure := map[string]int{}
				for postSecure["F12"] < 2 {
					select {
					case line := <-seen:
						for _, name := range []string{"s", "F12"} {
							if strings.Contains(strings.ToLower(line), strings.ToLower(", "+name+")")) {
								postSecure[name]++
							}
						}
					case <-ctx.Done():
						t.Fatalf("post-secure application events = %v: %v", postSecure, ctx.Err())
					}
				}
				if postSecure["s"] != 2 {
					t.Fatalf("post-secure bypass chord did not reach the application: %v", postSecure)
				}
				select {
				case event := <-listener.Commands():
					t.Fatalf("command escaped bypass after secure input: %s", event.Command)
				default:
				}
				if modifier == "Caps_Lock" {
					// The replayed chord toggled Caps Lock on again; restore it.
				drainLocks:
					for {
						select {
						case <-listener.LockStates():
						default:
							break drainLocks
						}
					}
					key("key", "Caps_Lock")
					for unlocked := false; !unlocked; {
						select {
						case state := <-listener.LockStates():
							unlocked = !state.Locked
						case <-ctx.Done():
							t.Fatal("Caps Lock did not unlock after secure input")
						}
					}
				}
				key("keydown", modifier, "key", "z", "keyup", modifier)
				next(input.ToggleCommandBypass)
				// Secure input clears the requested browse state. Restore it as
				// the focus coordinator does after returning to a document.
				listener.SetBrowseNavigation(true)
				listener.SetCommandBypass(false)
				wait(func() bool { return !listener.CommandBypassEnabled() && listener.BrowseNavigationEnabled() })
				key("key", "h")
				next(input.DocumentNextHeading)
				listener.SetBrowseNavigation(false)
				wait(func() bool { return !listener.browseApplied.Load() })
				key("keydown", modifier, "key", "s", "keyup", modifier)
				next(input.CycleSpeechMode)
			})
		}
	}
}
