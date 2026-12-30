// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
	"git.stormux.org/storm/cthulhu/internal/review"
)

func TestNativeBrowserResumePosition(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" && os.Getenv("CTHULHU_NATIVE_FIREFOX") != "1" {
		t.Skip("requires a private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	adapter := atspi.New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer adapter.Stop(context.Background())
	listener := xorg.New()
	if err := listener.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer listener.Stop(context.Background())
	commands := xorg.NewCommands([]string{"Insert", "KP_Insert"}, input.DesktopKeyboardLayout)
	if err := commands.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer commands.Stop(context.Background())
	worker, err := review.NewWorker(adapter, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.SetInputClock(listener.RecentInput); err != nil {
		t.Fatal(err)
	}
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer worker.Stop(context.Background())
	browser := newBrowserModeController(listener, commands, adapter)
	if err := browser.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer browser.Stop(context.Background())
	output := &ocrTestOutput{speech: make(chan speechRequest, 128)}
	logFile, err := os.Create(filepath.Join(t.TempDir(), "events.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	defer func() {
		if t.Failed() {
			contents, _ := os.ReadFile(logFile.Name())
			t.Log(string(contents[max(0, len(contents)-32000):]))
		}
	}()
	loopDone, commandDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(loopDone)
		logger := slog.New(slog.NewTextHandler(logFile, &slog.HandlerOptions{Level: slog.LevelDebug}))
		processEventsWithInput(ctx, logger, output, adapter, nil, worker, 20*time.Millisecond, nil, browser, nil, nil)
	}()
	go func() {
		defer close(commandDone)
		for {
			select {
			case <-ctx.Done():
				return
			case event := <-commands.Commands():
				// Mirror the runtime: key press times order commands against
				// native input delivered by the separate input listener.
				browser.observeCommand(event.Command, event.Timestamp)
				input := review.CommandInput{Time: event.Timestamp}
				if command := documentCaretCommand(event.Command); command != 0 {
					_ = worker.MoveDocumentCaretFrom(input, command)
				} else if target, level, backwards := documentReviewCommand(event.Command); target != 0 {
					_ = worker.MoveDocumentFrom(input, target, level, backwards)
				}
			}
		}
	}()
	defer func() { cancel(); <-loopDone; <-commandDone }()

	xdo := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "xdotool", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("xdotool %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	key := func(chord string) { xdo("key", "--clearmodifiers", chord) }
	waitForSpeech := func(match func(speechRequest) bool, want string) speechRequest {
		t.Helper()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for {
			select {
			case request := <-output.speech:
				if !strings.HasPrefix(request.Cause, "object:text-") {
					t.Logf("speech %s %s %q", request.Cause, request.Role, request.Text)
				}
				if match(request) {
					return request
				}
			case err := <-commands.Failures():
				t.Fatal(err)
			case <-timer.C:
				t.Fatalf("missing %s (browse=%t focus=%v)", want, commands.BrowseNavigationEnabled(), worker.Focus())
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	waitBrowse := func(enabled bool) {
		t.Helper()
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		// A page change can turn the key grabs off and on again at once. Wait
		// for a steady state, still far quicker than anyone can press a key.
		for steady := 0; steady < 10; steady++ {
			if commands.BrowseNavigationEnabled() != enabled {
				steady = -1
			}
			select {
			case <-deadline.C:
				t.Fatalf("browse navigation did not reach %t (focus=%v)", enabled, worker.Focus())
			case <-time.After(10 * time.Millisecond):
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	waitPage := func(page string) {
		t.Helper()
		waitForSpeech(func(request speechRequest) bool {
			return (request.Cause == "document-loaded" || request.Role == "document web") &&
				strings.Contains(request.Text, "Resume page "+page)
		}, "document "+page)
		waitBrowse(true)
	}
	openBravo := func() {
		t.Helper()
		// Resolve the actual link's screen bounds. Document viewport offsets
		// differ across providers and can change after history restoration.
		tree, err := adapter.CaptureDocument(ctx, worker.Focus())
		if err != nil {
			t.Fatalf("capture current document for Bravo link: %v", err)
		}
		root, err := tree.Root()
		if err != nil {
			t.Fatal(err)
		}
		doc, err := tree.NavigationDocument(ctx, root)
		if err != nil {
			t.Fatal(err)
		}
		var link atspi.ObjectID
		for _, node := range doc.Nodes {
			if node.Snapshot.Role == "link" && node.Snapshot.ElementID == "new-tab" {
				link = node.Reference.ID()
				break
			}
		}
		if !link.Valid() {
			t.Fatal("Bravo link missing from the current document")
		}
		geometry, err := adapter.CaptureOCRGeometry(ctx, link, nil)
		if err != nil || geometry.ScreenBounds.Empty() {
			t.Fatalf("Bravo link geometry: %v, %v", geometry.ScreenBounds, err)
		}
		bounds := geometry.ScreenBounds
		x, y := bounds.Min.X+bounds.Dx()/2, bounds.Min.Y+bounds.Dy()/2
		xdo("mousemove", "--sync", strconv.Itoa(x), strconv.Itoa(y), "click", "1")
		waitPage("Bravo")
	}
	heading := func(chord, want string) {
		t.Helper()
		key(chord)
		request := waitForSpeech(func(request speechRequest) bool {
			return request.Cause == "document-navigation"
		}, "structural navigation for "+want)
		if !strings.Contains(request.Text, want) {
			t.Fatalf("%s after %s: got %q", want, chord, request.Text)
		}
	}
	character := func(want string) {
		t.Helper()
		key("Right")
		request := waitForSpeech(func(request speechRequest) bool {
			return request.Cause == "document-caret"
		}, "character "+want)
		if request.Text != want {
			t.Fatalf("right arrow: got %q, want %q", request.Text, want)
		}
	}
	tab := func(chord, page string) {
		t.Helper()
		key(chord)
		waitForSpeech(func(request speechRequest) bool {
			return request.Role == "page tab" && strings.Contains(request.Text, page)
		}, "selected tab "+page)
		waitBrowse(true)
	}

	// Click in the already loaded fixture to establish native document focus.
	// F8 navigates within the tab without moving the saved reading position.
	xdo("mousemove", "500", "300", "click", "1")
	waitForSpeech(func(request speechRequest) bool {
		return strings.Contains(request.Text, "Resume page Alpha")
	}, "window or document Alpha")
	waitBrowse(true)
	// The page was already open, so either name can be spoken before the
	// click takes effect. Wait for quiet: a caret moved by the click would
	// cancel the next command.
	for quiet := false; !quiet; {
		select {
		case <-output.speech:
		case <-time.After(500 * time.Millisecond):
			quiet = true
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	key("ctrl+Home")
	waitForSpeech(func(request speechRequest) bool {
		return request.Cause == "document-caret" && strings.Contains(request.Text, "Section Alpha one")
	}, "first line of Alpha")
	heading("h", "Section Alpha two")
	key("F8")
	waitPage("Charlie")
	heading("h", "Section Charlie one")
	key("alt+Left")
	waitPage("Alpha")
	heading("h", "Section Alpha three")
	heading("shift+h", "Section Alpha two")

	openBravo()
	heading("h", "Section Bravo one")
	tab("ctrl+shift+Tab", "Resume page Alpha")
	heading("h", "Section Alpha three")
	tab("ctrl+Tab", "Resume page Bravo")
	heading("h", "Section Bravo two")
	character("e")

	browserWindow := xdo("getwindowfocus")
	otherWindow := exec.CommandContext(ctx, "xmessage", "-title", "Cthulhu resume other window", "Focus switch fixture")
	if err := otherWindow.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = otherWindow.Process.Kill()
		_ = otherWindow.Wait()
	}()
	other := xdo("search", "--sync", "--onlyvisible", "--name", "^Cthulhu resume other window$")
	xdo("windowfocus", other)
	waitBrowse(false)
	xdo("windowfocus", browserWindow)
	waitBrowse(true)
	character("c")
	heading("h", "Section Bravo three")
	character("e")
	key("F8")
	waitPage("Charlie")
	heading("h", "Section Charlie one")
	key("alt+Left")
	waitPage("Bravo")
	character("c")
	heading("shift+h", "Section Bravo two")

	openBravo()
	heading("h", "Section Bravo one")
	tab("ctrl+shift+Tab", "Resume page Bravo")
	heading("h", "Section Bravo three")
}
