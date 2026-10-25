package xorg

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
)

func TestNativeSuspendedQueuedKey(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	probe := filepath.Join(t.TempDir(), "suspension-probe")
	if out, err := exec.CommandContext(ctx, "cc", "-I.", "../../../tests/xorg_suspension_probe.c", "commands_native.c", "-o", probe, "-lX11", "-lXtst", "-lxkbcommon", "-lpthread").CombinedOutput(); err != nil {
		t.Fatalf("compile native probe: %v: %s", err, out)
	}
	for _, mode := range []string{"queued", "replay", "passive"} {
		t.Run(mode, func(t *testing.T) {
			if out, err := exec.CommandContext(ctx, probe, mode).CombinedOutput(); err != nil {
				t.Fatalf("native suspension: %v: %s", err, out)
			}
		})
	}
}

// Exercise the native grab owner, including the late SetCommandGrabs request
// made by accessibility focus handling after the native xterm handoff.
func TestNativeXTermHandoffKeepsKeypadReleased(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	for _, scenario := range []struct {
		name        string
		learn, held bool
	}{
		{name: "delayed_focus"},
		{name: "held_command", held: true},
		{name: "learn_mode", learn: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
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
				Pressed bool
				Symbol  uint32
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
			listener := NewCommands([]string{"Insert", "KP_Insert"}, input.DesktopKeyboardLayout)
			if err := listener.Start(ctx); err != nil {
				t.Fatal(err)
			}
			defer listener.Stop(context.Background())
			wait := func(predicate func() bool) {
				t.Helper()
				for !predicate() {
					select {
					case err := <-listener.Failures():
						t.Fatal(err)
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					case <-time.After(time.Millisecond):
					}
				}
			}
			focus := func(xterm bool) {
				t.Helper()
				wait(func() bool {
					select {
					case state := <-listener.FocusChanges():
						return state.Known && state.XTerm == xterm
					default:
						return false
					}
				})
			}
			key := func(args ...string) {
				t.Helper()
				if out, err := exec.CommandContext(ctx, "xdotool", args...).CombinedOutput(); err != nil {
					t.Fatalf("key injection: %v %s", err, out)
				}
			}
			command := func(want input.Command) {
				t.Helper()
				select {
				case got := <-listener.Commands():
					if got.Command != want {
						t.Fatalf("command = %s, want %s", got.Command, want)
					}
				case <-ctx.Done():
					t.Fatal("reader command did not arrive")
				}
			}
			focus(false)
			if scenario.learn {
				key("key", "Insert+h")
				command(input.ToggleLearnMode)
			} else {
				if scenario.held {
					defer exec.Command("xdotool", "keyup", "KP_Begin").Run()
					key("keydown", "KP_Begin")
				} else {
					key("key", "KP_Begin")
				}
				command(input.ReviewCurrentWord)
				if !scenario.held {
					wait(func() bool { return !listener.CommandGrabActive() })
				}
			}
			action(map[string]string{"action": "class", "name": "XTerm"})
			focus(true)
			if scenario.held {
				if !listener.CommandGrabActive() {
					t.Fatal("handoff released the keyboard before the command key")
				}
				key("keyup", "KP_Begin")
			}
			wait(func() bool { return !listener.commandsApplied.Load() })
			if !scenario.learn {
				listener.SetCommandGrabs(true)
			}
			// Let several native focus polls see the unchanged xterm. A late
			// accessibility resume must not reacquire any passive keypad grab.
			time.Sleep(3 * xtermFocusCheckInterval)
			for _, unknown := range []bool{false, true} {
				if unknown {
					action(map[string]string{"action": "unknown"})
					time.Sleep(2 * xtermFocusCheckInterval)
				}
				action(map[string]string{"action": "clear"})
				key("key", "KP_Begin")
				keys := action(map[string]string{"action": "state"})
				if len(keys) != 2 || keys[0].Symbol != 0xff9d || !keys[0].Pressed || keys[1].Symbol != 0xff9d || keys[1].Pressed {
					t.Fatalf("xterm keypad press/release = %+v; unknown=%t, grabs=%t, active=%t", keys, unknown, listener.CommandGrabsEnabled(), listener.CommandGrabActive())
				}
				select {
				case got := <-listener.Commands():
					t.Fatalf("xterm key became reader command: %+v", got)
				default:
				}
			}
			action(map[string]string{"action": "class", "name": "example"})
			action(map[string]string{"action": "activate"})
			focus(false)
			wait(listener.CommandGrabsEnabled)
			key("key", "KP_Begin")
			command(input.ReviewCurrentWord)
			wait(func() bool { return !listener.CommandGrabActive() })
		})
	}
}
