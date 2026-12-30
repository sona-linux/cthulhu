package xorg

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
)

func TestNativeModifierPressRelease(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	for range 2 {
		listener := New()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := listener.Start(ctx); err != nil {
			cancel()
			t.Fatal(err)
		}
		// Allow the asynchronous XRecord enable request to reach the server.
		time.Sleep(50 * time.Millisecond)
		if err := exec.Command("xdotool", "key", "Control_L", "Shift_L", "q").Run(); err != nil {
			t.Fatal(err)
		}
		presses, releases := 0, 0
		seenNames := map[string]bool{}
		for presses < 2 || releases < 2 {
			select {
			case event := <-listener.Events():
				if listener.ModifierKeycodes().Contains(event.Keycode) {
					seenNames[event.Name] = true
					if event.Pressed {
						presses++
					} else {
						releases++
					}
				}
			case <-ctx.Done():
				t.Fatal("lost Control/Shift press or release")
			}
		}
		if listener.Overflow() != 0 {
			t.Fatal("unexpected native overflow")
		}
		if !seenNames["Control_L"] || !seenNames["Shift_L"] {
			t.Fatalf("normalized modifier names = %v", seenNames)
		}
		if err := exec.Command("xdotool", "key", "F1", "Tab", "Left").Run(); err != nil {
			t.Fatal(err)
		}
		seenKinds := map[string]input.KeyKind{}
		for len(seenKinds) < 3 {
			select {
			case event := <-listener.Events():
				if event.Pressed && (event.Name == "F1" || event.Name == "Tab" || event.Name == "Left") {
					seenKinds[event.Text] = event.Kind
				}
			case <-ctx.Done():
				t.Fatalf("lost named non-printable key events: %v", seenKinds)
			}
		}
		if seenKinds["f1"] != input.KeyFunction || seenKinds["tab"] != input.KeyAction || seenKinds["left"] != input.KeyNavigation {
			t.Fatalf("normalized non-printable keys = %v", seenKinds)
		}
		// The events above establish XRecord readiness. Exercise server
		// autorepeat, then a real release/new press of the same movement key.
		waitUp := func(pressed bool) input.Event {
			t.Helper()
			for {
				select {
				case event := <-listener.Events():
					if event.Name == "Up" && event.Pressed == pressed {
						return event
					}
				case <-ctx.Done():
					t.Fatal("lost movement key event")
				}
			}
		}
		if err := exec.CommandContext(ctx, "xdotool", "keydown", "Up").Run(); err != nil {
			t.Fatal(err)
		}
		if waitUp(true).Repeat || !waitUp(true).Repeat {
			t.Fatal("held-key repeat was not distinguished from first press")
		}
		injected := make(chan error, 1)
		go func() {
			if err := exec.CommandContext(ctx, "xdotool", "keyup", "Up").Run(); err != nil {
				injected <- err
				return
			}
			injected <- exec.CommandContext(ctx, "xdotool", "key", "F2").Run()
		}()
		// Drain past the release using an ordered marker. A classic repeat's
		// release may already be queued before the actual key-up.
		released := false
		for !released {
			select {
			case event := <-listener.Events():
				if event.Name == "F2" && event.Pressed {
					released = true
				}
			case <-ctx.Done():
				t.Fatal("lost key release marker")
			}
		}
		if err := <-injected; err != nil {
			t.Fatal(err)
		}
		if err := exec.CommandContext(ctx, "xdotool", "key", "Up").Run(); err != nil {
			t.Fatal(err)
		}
		if waitUp(true).Repeat {
			t.Fatal("fresh movement press classified as repeat")
		}
		if err := listener.Stop(ctx); err != nil {
			t.Fatal(err)
		}
		if err := listener.Stop(ctx); err != nil {
			t.Fatal(err)
		}
		cancel()
	}
}

func TestNativeLearnModeCapturesKeysAndRestoresCommands(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	listener := NewCommands([]string{"Insert", "KP_Insert"}, input.DesktopKeyboardLayout)
	if err := listener.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer listener.Stop(context.Background())
	key := func(name string) {
		t.Helper()
		if out, err := exec.CommandContext(ctx, "xdotool", "key", name).CombinedOutput(); err != nil {
			t.Fatalf("send %s: %v %s", name, err, out)
		}
	}
	want := func(command input.Command) input.CommandEvent {
		t.Helper()
		select {
		case event := <-listener.Commands():
			if event.Command != command {
				t.Fatalf("got %+v, want %s", event, command)
			}
			return event
		case err := <-listener.Failures():
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return input.CommandEvent{}
	}
	key("Insert+F1")
	want(input.MessageCommand(0, false))
	if listener.LearnModeActive() {
		t.Fatal("message review entered learn mode")
	}
	key("Insert+Shift_L+F9")
	want(input.MessageCommand(8, true))
	for index := 9; index < 12; index++ {
		key(fmt.Sprintf("Insert+F%d", index+1))
		want(input.MessageCommand(index, false))
		key(fmt.Sprintf("Insert+Shift_L+F%d", index+1))
		want(input.MessageCommand(index, true))
	}
	for _, opener := range []string{"Insert+h"} {
		key(opener)
		want(input.ToggleLearnMode)
		if !listener.LearnModeActive() || !listener.CommandGrabActive() {
			t.Fatal("learn mode released keyboard after opening chord")
		}
		key("q")
		if event := want(input.LearnKey); event.KeyName != "q" || event.Chord.Symbol != 'q' {
			t.Fatalf("learn key = %+v", event)
		}
		key("Insert+q")
		want(input.LearnKey)
		if event := want(input.LearnKey); event.Chord.Symbol != 'q' || !event.Chord.CthulhuModifier {
			t.Fatalf("learned quit chord = %+v", event)
		}
		key("F1")
		want(input.LearnDocumentation)
		if listener.LearnModeActive() {
			t.Fatal("F1 did not release learn mode")
		}
	}
	key("Insert+h")
	want(input.ToggleLearnMode)
	key("F2")
	want(input.LearnDefaultShortcuts)
	key("Insert+h")
	want(input.ToggleLearnMode)
	key("F3")
	want(input.LearnApplicationShortcuts)
	key("Insert+h")
	want(input.ToggleLearnMode)
	key("Escape")
	want(input.ToggleLearnMode)
	key("Insert+h")
	want(input.ToggleLearnMode)
	key("Insert+h")
	want(input.LearnKey) // The modifier itself is also named in learn mode.
	want(input.ToggleLearnMode)
	if listener.LearnModeActive() || listener.CommandGrabActive() {
		t.Fatal("exit did not release keyboard")
	}
	key("Insert+h")
	want(input.ToggleLearnMode)
	key("Insert+h")
	want(input.LearnKey)
	want(input.ToggleLearnMode)
	if listener.LearnModeActive() {
		t.Fatal("Cthulhu H did not exit learn mode")
	}
	key("Insert+q")
	want(input.Quit)
	key("Insert+h")
	want(input.ToggleLearnMode)
	listener.SetSecureInputActive(true)
	for listener.LearnModeActive() || listener.CommandGrabActive() {
		select {
		case <-time.After(time.Millisecond):
		case <-ctx.Done():
			t.Fatal("secure mode retained learn keyboard grab")
		}
	}
	for listener.commandsApplied.Load() {
		select {
		case <-time.After(time.Millisecond):
		case <-ctx.Done():
			t.Fatal("secure mode retained command grabs")
		}
	}
	listener.SetSecureInputActive(false)
	for !listener.CommandGrabsEnabled() {
		select {
		case <-time.After(time.Millisecond):
		case <-ctx.Done():
			t.Fatal("unlock did not restore command grabs")
		}
	}
	key("Insert+h")
	if event := want(input.ToggleLearnMode); !event.LearnModeStarted {
		t.Fatal("learn mode did not restart after secure mode")
	}
	key("Escape")
	want(input.ToggleLearnMode)
}

func TestNativeLearnModeKeepsKeysFromFocusedApplication(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	logfile, err := os.CreateTemp(t.TempDir(), "xev-keys-*")
	if err != nil {
		t.Fatal(err)
	}
	defer logfile.Close()
	probe := exec.CommandContext(ctx, "xev", "-name", "Cthulhu Learn Capture", "-event", "keyboard")
	probe.Stdout = logfile
	if err := probe.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = probe.Process.Kill(); _ = probe.Wait() }()
	window := ""
	for window == "" {
		output, err := exec.CommandContext(ctx, "xdotool", "search", "--onlyvisible", "--name", "^Cthulhu Learn Capture$").Output()
		if err == nil {
			window = strings.TrimSpace(string(output))
		}
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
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
	for _, name := range []string{"Insert+h", "z", "Escape", "y"} {
		if output, err := exec.CommandContext(ctx, "xdotool", "key", name).CombinedOutput(); err != nil {
			t.Fatalf("send %s: %v %s", name, err, output)
		}
	}
	if err := probe.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = probe.Wait()
	contents, err := os.ReadFile(logfile.Name())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(contents), "keysym 0x7a, z") || !strings.Contains(string(contents), "keysym 0x79, y") {
		t.Fatalf("learned z leaked or ordinary y failed to reach application: %s", contents)
	}
}

func TestNativeBrowseKeyTransitions(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" {
		t.Skip("requires private browser X server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	listener := NewCommands([]string{"Insert", "KP_Insert"}, input.DesktopKeyboardLayout)
	if err := listener.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer listener.Stop(context.Background())
	key := func(args ...string) {
		t.Helper()
		if out, err := exec.CommandContext(ctx, "xdotool", args...).CombinedOutput(); err != nil {
			t.Fatalf("keys: %v %s", err, out)
		}
	}
	ready := func(want bool) {
		t.Helper()
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for listener.browseApplied.Load() != want {
			select {
			case <-tick.C:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	command := func(want input.Command) {
		t.Helper()
		select {
		case got := <-listener.Commands():
			if got.Command != want {
				t.Fatalf("command %s want %s", got.Command, want)
			}
		case err := <-listener.Failures():
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	listener.SetBrowseNavigation(true)
	ready(true)
	for _, tc := range []struct {
		letter string
		want   input.Command
	}{
		{"h", input.DocumentNextHeading},
		{"k", input.DocumentNextLink},
		{"b", input.DocumentNextButton},
		{"x", input.DocumentNextCheckBox},
		{"l", input.DocumentNextList},
		{"s", input.DocumentNextSeparator},
		{"q", input.DocumentNextBlockQuote},
		{"c", input.DocumentNextComboBox},
		{"e", input.DocumentNextEntry},
		{"f", input.DocumentNextFormField},
		{"g", input.DocumentNextImage},
		{"m", input.DocumentNextLandmark},
		{"i", input.DocumentNextListItem},
		{"d", input.DocumentNextLiveRegion},
		{"p", input.DocumentNextParagraph},
		{"r", input.DocumentNextRadioButton},
		{"t", input.DocumentNextTable},
		{"u", input.DocumentNextUnvisitedLink},
		{"v", input.DocumentNextVisitedLink},
		{"a", input.DocumentNextClickable},
		{"o", input.DocumentNextChunk},
	} {
		key("keydown", tc.letter)
		command(tc.want)
		key("keyup", tc.letter)
	}
	key("key", "shift+x")
	command(input.DocumentPreviousCheckBox)
	for _, tc := range []struct {
		key  string
		want input.Command
	}{
		{"Down", input.DocumentCaretNextLine},
		{"Up", input.DocumentCaretPreviousLine},
		{"Right", input.DocumentCaretNextCharacter},
		{"Left", input.DocumentCaretPreviousCharacter},
		{"ctrl+Right", input.DocumentCaretNextWord},
		{"ctrl+Left", input.DocumentCaretPreviousWord},
		{"Home", input.DocumentCaretLineStart},
		{"End", input.DocumentCaretLineEnd},
		{"ctrl+Home", input.DocumentCaretDocumentStart},
		{"ctrl+End", input.DocumentCaretDocumentEnd},
	} {
		key("key", tc.key)
		command(tc.want)
	}
	for _, level := range []int{1, 2, 3, 4, 5, 6} {
		key("key", fmt.Sprintf("%d", level))
		command(input.Command(fmt.Sprintf("document-next-heading-at-level-%d", level)))
		key("key", fmt.Sprintf("shift+%d", level))
		command(input.Command(fmt.Sprintf("document-previous-heading-at-level-%d", level)))
	}
	key("key", "Return")
	command(input.DocumentActivate)
	listener.SetNativeButtonFocus(true)
	for !listener.nativeButtonApplied.Load() {
		select {
		case <-ctx.Done():
			t.Fatal("button focus policy was not applied")
		case <-time.After(time.Millisecond):
		}
	}
	key("key", "Return")
	select {
	case got := <-listener.Commands():
		t.Fatalf("native button Return was consumed as %s", got.Command)
	case <-time.After(100 * time.Millisecond):
	}
	listener.SetNativeButtonFocus(false)
	for listener.nativeButtonApplied.Load() {
		select {
		case <-ctx.Done():
			t.Fatal("button focus policy was not cleared")
		case <-time.After(time.Millisecond):
		}
	}
	key("key", "Return")
	command(input.DocumentActivate)
	key("keydown", "h")
	command(input.DocumentNextHeading)
	// The press has reached X11 before changing policy. Its release must remain
	// owned by the original chord even though the next h will pass through.
	listener.SetBrowseNavigation(false)
	key("keyup", "h")
	ready(false)
	key("key", "alt+shift+k", "alt+shift+a")
	select {
	case got := <-listener.Commands():
		t.Fatalf("list shortcut consumed outside browse mode: %s", got.Command)
	case <-time.After(100 * time.Millisecond):
	}
	listener.SetBrowseNavigation(true)
	ready(true)
	key("key", "Num_Lock")
	key("key", "shift+h")
	command(input.DocumentPreviousHeading)
	key("key", "Num_Lock")
	key("keydown", "Insert", "keydown", "a", "keyup", "Insert", "keyup", "a")
	command(input.ToggleDocumentMode)
	key("keydown", "Insert", "keydown", "ctrl", "keydown", "space", "keyup", "space", "keyup", "ctrl", "keyup", "Insert")
	command(input.ApplicationPreferences)
	key("key", "Insert+shift+space")
	command(input.ApplicationPreferences)
	key("key", "Insert+ctrl+shift+space")
	command(input.ChooseApplicationPreferences)
	key("key", "h")
	command(input.DocumentNextHeading)
	// Chromium can move raw X input focus into a child while its foreground
	// client remains the same. Browse arrows must remain owned across that
	// transition; an exact XGetInputFocus comparison loses every later arrow.
	parentOutput, err := exec.CommandContext(ctx, "xdotool", "getwindowfocus").Output()
	if err != nil {
		t.Fatal(err)
	}
	parent := strings.TrimSpace(string(parentOutput))
	childFocus := exec.CommandContext(ctx, "python3", "tests/x11_focus_child.py", parent)
	childFocus.Dir = "../../.."
	childFocus.Stderr = os.Stderr
	childInput, err := childFocus.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	childOutput, err := childFocus.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := childFocus.Start(); err != nil {
		t.Fatal(err)
	}
	defer childFocus.Process.Kill()
	childID := bufio.NewScanner(childOutput)
	if !childID.Scan() {
		t.Fatalf("child focus fixture did not start: %v", childID.Err())
	}
	if got, err := exec.CommandContext(ctx, "xdotool", "getwindowfocus").Output(); err != nil ||
		strings.TrimSpace(string(got)) != childID.Text() {
		t.Fatalf("X input focus did not move to child: %q, %v", got, err)
	}
	key("key", "Down")
	command(input.DocumentCaretNextLine)
	// Native focus keys must still reach the application after consecutive
	// browse arrows; Steam uses Tab and Escape for its own navigation.
	key("key", "Up")
	command(input.DocumentCaretPreviousLine)
	key("key", "Down")
	command(input.DocumentCaretNextLine)
	for listener.grabActive.Load() {
		select {
		case <-time.After(time.Millisecond):
		case <-ctx.Done():
			t.Fatal("browse keyboard grab was not released")
		}
	}
	childKeys := make(chan string, 2)
	go func() {
		defer close(childKeys)
		for childID.Scan() {
			select {
			case childKeys <- childID.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	key("key", "Tab")
	key("key", "Escape")
	for _, want := range []string{"Tab", "Escape"} {
		select {
		case got, ok := <-childKeys:
			if !ok || got != want {
				t.Fatalf("focused child received %q, want %q", got, want)
			}
		case <-ctx.Done():
			t.Fatalf("%s did not reach the focused child after browse arrows", want)
		}
	}
	if _, err := childInput.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	if err := childFocus.Wait(); err != nil {
		t.Fatal(err)
	}

	// Browse grabs are updated asynchronously after focus changes. Every
	// passively grabbed browse key must be replayed if it arrives while the
	// recorded browser window is no longer focused.
	xterm := exec.CommandContext(ctx, "xterm", "-T", "Cthulhu Browse Replay", "-e", "bash", "-c", "IFS= read -r -n 1 value; test \"$value\" = q")
	if err := xterm.Start(); err != nil {
		t.Fatal(err)
	}
	window := ""
	for window == "" {
		output, err := exec.CommandContext(ctx, "xdotool", "search", "--onlyvisible", "--name", "^Cthulhu Browse Replay$").Output()
		if err == nil {
			window = strings.TrimSpace(string(output))
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	key("windowfocus", window)
	key("key", "q")
	if err := xterm.Wait(); err != nil {
		t.Fatalf("stale browse grab did not replay q to the new focus: %v", err)
	}
	if err := listener.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	// Reacquisition proves cleanup released both static and browse grabs.
	next := NewCommands([]string{"Insert", "KP_Insert"}, input.DesktopKeyboardLayout)
	if err := next.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer next.Stop(context.Background())
}

func TestNativeCommandGrabSuspensionAndRestoration(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	listener := NewCommands([]string{"Insert", "KP_Insert"}, input.DesktopKeyboardLayout)
	if err := listener.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer listener.Stop(context.Background())
	ready := func(listener *CommandListener, want bool) {
		t.Helper()
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for listener.commandsApplied.Load() != want {
			select {
			case <-ticker.C:
			case err := <-listener.Failures():
				t.Fatal(err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}

	ready(listener, true)
	listener.SetCommandGrabs(false)
	ready(listener, false)

	reacquire := NewCommands([]string{"Insert", "KP_Insert"}, input.DesktopKeyboardLayout)
	if err := reacquire.Start(ctx); err != nil {
		t.Fatalf("suspended listener still owned command grabs: %v", err)
	}
	if err := reacquire.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}

	listener.SetCommandGrabs(true)
	ready(listener, true)
	select {
	case err := <-listener.Failures():
		t.Fatal(err)
	default:
	}
}

func TestNativeActiveWindowIsXTerm(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	xterm := exec.CommandContext(ctx, "xterm", "-T", "Cthulhu XTerm Match", "-e", "sleep", "3")
	if err := xterm.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = xterm.Wait()
	}()
	var window string
	for window == "" {
		output, err := exec.CommandContext(ctx, "xdotool", "search", "--onlyvisible", "--name", "^Cthulhu XTerm Match$").Output()
		if err == nil {
			window = strings.TrimSpace(string(output))
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := exec.CommandContext(ctx, "xdotool", "windowfocus", window).Run(); err != nil {
		t.Fatal(err)
	}
	// The private display has no window manager to publish the active window.
	publish := "import sys; from Xlib import Xatom, display; d = display.Display(); " +
		"d.screen().root.change_property(d.intern_atom('_NET_ACTIVE_WINDOW'), Xatom.WINDOW, 32, [int(sys.argv[1])]); d.sync()"
	if output, err := exec.CommandContext(ctx, "/usr/bin/python3", "-c", publish, window).CombinedOutput(); err != nil {
		t.Fatalf("publish active window: %v %s", err, output)
	}
	defer func() { _ = exec.Command("xprop", "-root", "-remove", "_NET_ACTIVE_WINDOW").Run() }()
	for !ActiveWindowIsXTerm() {
		select {
		case <-ctx.Done():
			t.Fatal("active X11 window was not identified as XTerm")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestNativeDispatchBeforeRelease(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	for _, layout := range []input.KeyboardLayout{input.DesktopKeyboardLayout, input.LaptopKeyboardLayout} {
		for _, modifierFirst := range []bool{false, true} {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			listener := NewCommands([]string{"Insert"}, layout)
			if err := listener.Start(ctx); err != nil {
				cancel()
				t.Fatal(err)
			}
			defer listener.Stop(context.Background())
			heldKeys := make(map[string]bool)
			defer func() {
				// A failed press-time assertion must not leave synthetic keys
				// held on the display shared by the remaining native tests.
				cleanupContext, cleanupCancel := context.WithTimeout(context.Background(), time.Second)
				defer cleanupCancel()
				for name := range heldKeys {
					if out, err := exec.CommandContext(cleanupContext, "xdotool", "keyup", name).CombinedOutput(); err != nil {
						t.Errorf("release held %s: %v %s", name, err, out)
					}
				}
			}()
			key := func(args ...string) {
				t.Helper()
				if args[0] == "keydown" {
					heldKeys[args[1]] = true
				}
				if out, err := exec.CommandContext(ctx, "xdotool", args...).CombinedOutput(); err != nil {
					t.Fatalf("keys: %v %s", err, out)
				}
				if args[0] == "keyup" {
					delete(heldKeys, args[1])
				}
			}
			type bindingCase struct {
				keys []string
				want input.Command
			}
			cases := []bindingCase{
				{[]string{"Insert", "t"}, input.PresentTime},
				{[]string{"Insert", "t"}, input.PresentDate},
				{[]string{"Insert", "Shift_L", "c"}, input.PresentClipboard},
				{[]string{"Insert", "Control_L", "h"}, input.ShowSpeechHistory},
				{[]string{"Insert", "Shift_L", "d"}, input.ToggleSpeechMonitor},
				{[]string{"Insert", "space"}, input.Preferences},
				{[]string{"Insert", "Control_L", "Up"}, input.ObjectParent},
				{[]string{"Insert", "h"}, input.ToggleLearnMode},
				{[]string{"Insert", "a"}, input.ToggleDocumentMode},
			}
			if layout == input.DesktopKeyboardLayout {
				cases = append(cases, bindingCase{[]string{"KP_Add"}, input.ReadAll}, bindingCase{[]string{"Insert", "equal"}, input.PresentCellFormula})
				cases = append(cases, bindingCase{[]string{"KP_Enter"}, input.WhereAmI}, bindingCase{[]string{"KP_Up"}, input.ReviewCurrentLine})
				cases = append(cases, bindingCase{[]string{"Insert", "KP_Enter"}, input.PresentWindowTitle})
				cases = append(cases, bindingCase{[]string{"KP_Divide"}, input.PointerLeftClick}, bindingCase{[]string{"KP_Multiply"}, input.PointerRightClick},
					bindingCase{[]string{"Insert", "KP_Divide"}, input.PointerMoveToItem})
				cases = append(cases,
					bindingCase{[]string{"KP_Down"}, input.ReviewCurrentCharacter},
					bindingCase{[]string{"KP_Down"}, input.ReviewPhoneticCharacter},
					bindingCase{[]string{"KP_Begin"}, input.ReviewCurrentWord},
					bindingCase{[]string{"KP_Begin"}, input.ReviewSpellWord},
					bindingCase{[]string{"KP_Begin"}, input.ReviewPhoneticWord})
			} else {
				cases = append(cases, bindingCase{[]string{"Insert", "semicolon"}, input.ReadAll})
				cases = append(cases, bindingCase{[]string{"Insert", "Return"}, input.WhereAmI}, bindingCase{[]string{"Insert", "i"}, input.ReviewCurrentLine})
				cases = append(cases, bindingCase{[]string{"Insert", "slash"}, input.PresentWindowTitle})
				cases = append(cases, bindingCase{[]string{"Insert", "7"}, input.PointerLeftClick}, bindingCase{[]string{"Insert", "8"}, input.PointerRightClick},
					bindingCase{[]string{"Insert", "9"}, input.PointerMoveToItem})
				cases = append(cases,
					bindingCase{[]string{"Insert", "comma"}, input.ReviewCurrentCharacter},
					bindingCase{[]string{"Insert", "comma"}, input.ReviewPhoneticCharacter},
					bindingCase{[]string{"Insert", "k"}, input.ReviewCurrentWord},
					bindingCase{[]string{"Insert", "k"}, input.ReviewSpellWord},
					bindingCase{[]string{"Insert", "k"}, input.ReviewPhoneticWord})
			}
			cases = append(cases, bindingCase{[]string{"Insert", "q"}, input.Quit})
			for _, tc := range cases {
				for _, name := range tc.keys {
					key("keydown", name)
				}
				select {
				case got := <-listener.Commands():
					if got.Command != tc.want {
						t.Fatalf("command = %s, want %s", got.Command, tc.want)
					}
					if tc.want == input.ToggleLearnMode && !got.LearnModeStarted {
						t.Fatal("Cthulhu+H did not start learn mode on press")
					}
				case err := <-listener.Failures():
					t.Fatal(err)
				case <-ctx.Done():
					t.Fatalf("no press-time %s: %v", tc.want, ctx.Err())
				}
				// Cancellation occurs while Quit is still physically held.
				if tc.want == input.Quit {
					listener.cancel()
				}
				for i := range tc.keys {
					index := len(tc.keys) - 1 - i
					if modifierFirst {
						index = i
					}
					key("keyup", tc.keys[index])
				}
				if tc.want == input.ToggleLearnMode {
					// Leave learn mode before checking ordinary shortcuts again.
					key("keydown", "Escape")
					select {
					case got := <-listener.Commands():
						if got.Command != input.ToggleLearnMode || got.LearnModeStarted {
							t.Fatalf("learn mode exit = %+v", got)
						}
					case err := <-listener.Failures():
						t.Fatal(err)
					case <-ctx.Done():
						t.Fatalf("no press-time learn mode exit: %v", ctx.Err())
					}
					key("keyup", "Escape")
				}
			}
			if err := listener.Stop(ctx); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-listener.Commands():
				t.Fatalf("release dispatched %s", got.Command)
			default:
			}
			cancel()
		}
	}
}

func TestNativeSecureInputDropsKeysAndRestoresGrabs(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	keys := New()
	if err := keys.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer keys.Stop(context.Background())
	commands := NewCommands([]string{"Insert", "KP_Insert"}, input.DesktopKeyboardLayout)
	if err := commands.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer commands.Stop(context.Background())
	commands.SetBrowseNavigation(true)
	key := func(name string) {
		t.Helper()
		if out, err := exec.CommandContext(ctx, "xdotool", "key", name).CombinedOutput(); err != nil {
			t.Fatalf("key: %v %s", err, out)
		}
	}
	// A received event establishes that the XRecord listener is ready.
	time.Sleep(50 * time.Millisecond)
	key("F1")
	select {
	case <-keys.Events():
	case <-ctx.Done():
		t.Fatal("XRecord did not become ready")
	}
	keys.SetSecureInputActive(true)
	commands.SetSecureInputActive(true)
	commands.SetCommandGrabs(true) // Simulate foreground polling during lock.
	for commands.commandsApplied.Load() {
		select {
		case <-time.After(time.Millisecond):
		case <-ctx.Done():
			t.Fatal("secure mode did not release native grabs")
		}
	}
	// Another X11 client must actually be able to take the same passive grabs.
	other := NewCommands([]string{"Insert", "KP_Insert"}, input.DesktopKeyboardLayout)
	if err := other.Start(ctx); err != nil {
		t.Fatalf("secure listener retained grabs: %v", err)
	}
	if err := other.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	key("h")
	key("Return")
	select {
	case event := <-keys.Events():
		t.Fatalf("secure input was captured: %v", event.Kind)
	case <-time.After(100 * time.Millisecond):
	}
	select {
	case <-commands.Commands():
		t.Fatal("command executed during secure input")
	default:
	}
	if keys.RecentInput().Sequence != 0 {
		t.Fatal("secure input retained presentation intent")
	}
	keys.SetSecureInputActive(false)
	commands.SetSecureInputActive(false)
	for !commands.CommandGrabsEnabled() {
		select {
		case <-time.After(time.Millisecond):
		case <-ctx.Done():
			t.Fatal("unlock did not restore grabs")
		}
	}
	key("F1")
	select {
	case event := <-keys.Events():
		if event.Name != "F1" {
			t.Fatalf("unlock replayed stale key %q", event.Name)
		}
	case <-ctx.Done():
		t.Fatal("unlock did not restore XRecord events")
	}
}

func TestNativeCustomBindingsUpdateAndRelease(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Own a foreground client; browse-only grabs deliberately replay when
	// no client owns focus or the foreground window has changed.
	probe := exec.CommandContext(ctx, "/usr/bin/python3", "-u", "../../../tests/x11_key_routing_fixture.py")
	probeInput, err := probe.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	probeOutput, err := probe.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	probe.Stderr = os.Stderr
	if err := probe.Start(); err != nil {
		t.Fatal(err)
	}
	// End of input lets the fixture restore the active window property. Killing
	// it would leave a dead window active for later tests on this display.
	defer func() { _ = probeInput.Close(); _ = probe.Wait() }()
	var ready routingReply
	if err := json.NewDecoder(probeOutput).Decode(&ready); err != nil {
		t.Fatal(err)
	}
	if ready.Windows["document"] == 0 {
		t.Fatal("routing fixture did not create a client window")
	}
	window := fmt.Sprint(ready.Windows["document"])
	if err := exec.CommandContext(ctx, "xdotool", "windowfocus", window).Run(); err != nil {
		t.Fatal(err)
	}
	listener := NewCommands([]string{"Insert"}, input.DesktopKeyboardLayout)
	custom := []input.BindingOverride{
		{Layout: input.DesktopKeyboardLayout, Scope: "global", Command: input.Preferences, Keys: []string{"Cthulhu+Ctrl+Alt+y", "F9"}},
		{Layout: input.DesktopKeyboardLayout, Scope: "browse", Command: input.DocumentNextHeading, Keys: []string{"F6"}},
	}
	if err := listener.SetKeyBindings(ctx, custom); err != nil {
		t.Fatal(err)
	}
	if err := listener.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer listener.Stop(context.Background())
	key := func(args ...string) {
		t.Helper()
		if out, err := exec.CommandContext(ctx, "xdotool", args...).CombinedOutput(); err != nil {
			t.Fatalf("keys: %v %s", err, out)
		}
	}
	command := func(want input.Command) {
		t.Helper()
		select {
		case got := <-listener.Commands():
			if got.Command != want {
				t.Fatalf("command %s want %s", got.Command, want)
			}
		case err := <-listener.Failures():
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	key("keydown", "Insert", "keydown", "Control_L", "keydown", "Alt_L", "keydown", "y")
	command(input.Preferences)
	// Queue a new configuration while Y is held: it must wait for releases.
	applied := make(chan error, 1)
	go func() { applied <- listener.SetKeyBindings(ctx, nil) }()
	select {
	case err := <-applied:
		t.Fatalf("update completed while keys were held: %v", err)
	case <-time.After(40 * time.Millisecond):
	}
	key("keyup", "Insert", "keyup", "Control_L", "keyup", "Alt_L", "keyup", "y")
	if err := <-applied; err != nil {
		t.Fatal(err)
	}
	key("keydown", "Insert", "key", "space", "keyup", "Insert")
	command(input.Preferences)
	if err := listener.SetKeyBindings(ctx, custom); err != nil {
		t.Fatal(err)
	}
	key("key", "F9")
	command(input.Preferences)
	listener.SetBrowseNavigation(true)
	for !listener.BrowseNavigationEnabled() {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	key("keydown", "F6")
	command(input.DocumentNextHeading)
	listener.SetBrowseNavigation(false)
	if listener.BrowseNavigationReleased() {
		t.Fatal("browse release was reported before the held navigation key was released")
	}
	key("keyup", "F6")
	for !listener.BrowseNavigationReleased() {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	key("key", "F6")
	key("key", "F9")
	command(input.Preferences) // F6 outside browse mode must not dispatch.
	competitor := NewCommands([]string{"KP_Insert"}, input.LaptopKeyboardLayout)
	if err := competitor.SetKeyBindings(ctx, []input.BindingOverride{{Layout: input.LaptopKeyboardLayout, Scope: "global", Command: input.PresentDate, Keys: []string{"F10"}}}); err != nil {
		t.Fatal(err)
	}
	if err := competitor.Start(ctx); err != nil {
		t.Fatal(err)
	}
	collision := input.CloneBindingOverrides(custom)
	collision[0].Keys = []string{"F10"}
	if err := listener.SetKeyBindings(ctx, collision); err == nil {
		t.Fatal("accepted conflicting native grab")
	}
	key("key", "F9")
	command(input.Preferences) // Native rollback retained the old shortcut.
	browseCollision := input.CloneBindingOverrides(custom)
	browseCollision[1].Keys = []string{"F10"}
	if err := listener.SetKeyBindings(ctx, browseCollision); err == nil {
		t.Fatal("accepted conflicting prospective browse grab")
	}
	key("key", "F9")
	command(input.Preferences)
	if err := competitor.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	unavailable := input.CloneBindingOverrides(custom)
	unavailable[0].Keys = []string{"Cthulhu+F35"}
	if err := listener.SetKeyBindings(ctx, unavailable); err == nil {
		t.Fatal("accepted unavailable key")
	}
	key("key", "F9")
	command(input.Preferences) // Rejected update preserved the previous router.
}

func TestNativeModifierConfigurationUpdate(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_X11") != "1" {
		t.Skip("requires isolated X11 display")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	listener := NewCommands([]string{"Insert"}, input.DesktopKeyboardLayout)
	if err := listener.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer listener.Stop(context.Background())
	key := func(args ...string) {
		t.Helper()
		if out, err := exec.CommandContext(ctx, "xdotool", args...).CombinedOutput(); err != nil {
			t.Fatalf("keys: %v %s", err, out)
		}
	}
	command := func(want input.Command) {
		t.Helper()
		select {
		case got := <-listener.Commands():
			if got.Command != want {
				t.Fatalf("command %s want %s", got.Command, want)
			}
		case err := <-listener.Failures():
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	lockState := func() string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "xset", "q").Output()
		if err != nil {
			t.Fatal(err)
		}
		fields := strings.Fields(string(out))
		for i, field := range fields {
			if field == "LED" && i+2 < len(fields) && fields[i+1] == "mask:" {
				return fields[i+2]
			}
		}
		t.Fatalf("missing keyboard LED mask: %s", out)
		return ""
	}
	initialLock := lockState()
	key("key", "Caps_Lock")
	if lockState() == initialLock {
		t.Fatal("ordinary Caps Lock did not toggle before configuration")
	}
	key("keydown", "Insert", "keydown", "space")
	command(input.Preferences)
	applied := make(chan error, 1)
	go func() {
		applied <- listener.SetKeyboardConfiguration(ctx, input.LaptopKeyboardLayout, []string{"Caps_Lock"}, nil)
	}()
	select {
	case err := <-applied:
		t.Fatalf("modifier update completed with keys held: %v", err)
	case <-time.After(40 * time.Millisecond):
	}
	key("keyup", "Insert", "keyup", "space")
	if err := <-applied; err != nil {
		t.Fatal(err)
	}
	before := lockState()
	key("keydown", "Caps_Lock", "keydown", "semicolon", "keyup", "Caps_Lock", "keyup", "semicolon")
	command(input.ReadAll) // Laptop bindings became active with the modifier.
	key("keydown", "Caps_Lock", "key", "space", "keyup", "Caps_Lock")
	command(input.Preferences)
	if after := lockState(); after != before {
		t.Fatalf("Caps Lock commands changed lock state: %s -> %s", before, after)
	}
	if before != initialLock {
		t.Fatalf("configuring Caps Lock did not clear existing capitalization: %s -> %s", initialLock, before)
	}
	key("key", "Caps_Lock")
	if after := lockState(); after != before {
		t.Fatalf("configured Caps Lock alone toggled capitalization: %s -> %s", before, after)
	}
	key("keydown", "Caps_Lock", "key", "y", "keyup", "Caps_Lock")
	if after := lockState(); after != before {
		t.Fatalf("unbound Caps Lock chord toggled capitalization: %s -> %s", before, after)
	}
	competitor := NewCommands([]string{"KP_Insert"}, input.DesktopKeyboardLayout)
	if err := competitor.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := listener.SetKeyboardConfiguration(ctx, input.DesktopKeyboardLayout, []string{"KP_Insert"}, nil); err == nil {
		t.Fatal("accepted conflicting modifier grab")
	}
	key("keydown", "Caps_Lock", "key", "semicolon", "keyup", "Caps_Lock")
	command(input.ReadAll) // Failed update retained both layout and Caps Lock.
	if err := competitor.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if err := listener.SetKeyboardConfiguration(ctx, input.DesktopKeyboardLayout, []string{"Insert", "KP_Insert", "Caps_Lock"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, modifier := range []string{"Insert", "KP_Insert", "Caps_Lock"} {
		key("keydown", modifier, "key", "space", "keyup", modifier)
		command(input.Preferences)
	}
	// With every modifier disabled, a shortcut without Cthulhu remains usable.
	custom := []input.BindingOverride{{Layout: input.DesktopKeyboardLayout, Scope: "global", Command: input.Preferences, Keys: []string{"F9"}}}
	if err := listener.SetKeyboardConfiguration(ctx, input.DesktopKeyboardLayout, nil, custom); err != nil {
		t.Fatal(err)
	}
	key("keydown", "Insert", "key", "space", "keyup", "Insert")
	key("key", "F9")
	command(input.Preferences)
	key("key", "Caps_Lock")
	if lockState() == before {
		t.Fatal("unchecked Caps Lock did not restore normal lock behavior")
	}
	key("key", "Caps_Lock")
	if lockState() != before {
		t.Fatal("unchecked Caps Lock did not unlock normally")
	}

	if err := listener.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	// An empty modifier set must also be accepted on restart.
	empty := NewCommands(nil, input.LaptopKeyboardLayout)
	if err := empty.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := empty.Stop(ctx); err != nil {
		t.Fatal(err)
	}
}
