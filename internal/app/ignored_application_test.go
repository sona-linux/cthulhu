// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
)

func lastGrab(recorder *commandGrabRecorder) bool {
	values := recorder.grabs()
	return len(values) == 0 || values[len(values)-1]
}

func TestIgnoredAndTerminalHandoffsAreIndependent(t *testing.T) {
	commands := &commandGrabRecorder{}
	gate := newFocusGate(commands)
	if !gate.SetSuspended(true) || gate.SetIgnored(true) || !gate.Suspended() || !gate.Ignored() {
		t.Fatal("second handoff was reported as a new suspension")
	}
	// The native monitor enables grabs itself before reporting that XTerm lost
	// focus. An ignored application must still get its keys.
	commands.SetCommandGrabs(true)
	if gate.SetSuspended(false) || !gate.Suspended() || lastGrab(commands) {
		t.Fatal("leaving XTerm resumed the reader inside an ignored application")
	}
	if !gate.SetIgnored(false) || gate.Suspended() || !lastGrab(commands) {
		t.Fatal("leaving the ignored application did not resume the reader")
	}
}

func TestIgnoredApplicationSilencesFocusAndBackgroundEvents(t *testing.T) {
	speech := &fakeSpeechQueue{spoken: make(chan string, 8), interrupt: make(chan struct{}, 8)}
	adapter := &fakeAdapter{events: make(chan atspi.Event, 8)}
	commands := &commandGrabRecorder{commands: make(chan input.CommandEvent, 1), failures: make(chan error, 1)}
	gate := newFocusGate(commands)
	gate.speech = speech
	live := &liveSettings{}
	live.Store(config.DefaultSettings())
	live.setIgnoredApplications([]string{"Example Game"})
	ctx, cancel := context.WithCancel(context.Background())
	completed := make(chan struct{})
	go func() {
		defer close(completed)
		processEventsWithInput(ctx, slog.New(slog.DiscardHandler),
			outputQueue{speech: gatedSpeech{speech: speech, gate: gate}}, adapter, nil, nil, 0, live, nil, gate, nil)
	}()
	defer func() { cancel(); <-completed }()

	expect := func(want string) {
		t.Helper()
		select {
		case got := <-speech.spoken:
			if got != want {
				t.Fatalf("speech = %q, want %q", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for %q", want)
		}
	}
	home := atspi.NewSnapshot("/home", "Home", "push button", "", "")
	home.ApplicationName = "Browser"
	game := atspi.NewSnapshot("/game", "Play", "push button", "", "")
	game.ApplicationName = "Example Game"
	alert := atspi.NewSnapshot("/alert", "Paused", "alert", "", "Paused")
	alert.ApplicationName = "Example Game"
	done := atspi.NewSnapshot("/done", "Done", "push button", "", "")
	done.ApplicationName = "Browser"

	adapter.events <- atspi.NewEvent(atspi.FocusEvent, home)
	expect("Home, push button")
	// While another application has focus its announcements are still dropped,
	// and it does not suspend the reader.
	adapter.events <- atspi.NewEventWithPayload(atspi.AnnouncementEvent, game, "Score 10")
	adapter.events <- atspi.NewEvent("window:create", alert)
	adapter.events <- atspi.NewEvent(atspi.FocusEvent, game)
	deadline := time.Now().Add(time.Second)
	for !gate.Ignored() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !gate.Suspended() || lastGrab(commands) {
		t.Fatal("ignored application did not receive the keyboard")
	}
	adapter.events <- atspi.NewEventWithPayload(atspi.AnnouncementEvent, game, "Score 20")
	adapter.events <- atspi.NewEvent(atspi.FocusEvent, done)
	expect("Done, push button")
	if gate.Suspended() || !lastGrab(commands) {
		t.Fatal("reader did not resume in the next application")
	}
}

func TestIgnoredNativeWindowWithoutAccessibility(t *testing.T) {
	titles, queue, _ := titleControllerFixture(t)
	titles.state.owner.clear()
	titles.gate = newFocusGate(nil)
	titles.speech = gatedSpeech{speech: queue, gate: titles.gate}
	titles.live.setIgnoredApplications([]string{"example-game"})
	source := &titleProbeSource{}
	titles.source, titles.foreground = source, source
	show := func(epoch, window uint64, application, title string) {
		source.title = atspi.ForegroundTitle{Epoch: epoch, Title: xorg.WindowTitle{Window: window, TitleWindow: window, Title: title, Application: application}}
		titles.state.foregroundState = source.Foreground()
		titles.nativeChanged()
	}
	show(1, 20, "example-game", "Example Game")
	if !titles.gate.Suspended() {
		t.Fatal("ignored window without AT-SPI was not handed off")
	}
	titles.flush()
	if len(queue.requests) != 1 || queue.requests[0].Text != "Example Game" {
		t.Fatalf("window introduction = %+v", queue.requests)
	}
	show(1, 20, "example-game", "Example Game, level 2")
	titles.flush()
	if len(queue.requests) != 1 {
		t.Fatal("ignored window announced a title change")
	}
	show(2, 30, "example-panel", "Panel")
	if titles.gate.Suspended() {
		t.Fatal("reader did not resume in a window without AT-SPI")
	}
	// Accessible focus knows this window by another name. A title change in
	// the same foreground must not undo that decision.
	titles.gate.SetIgnored(true)
	show(2, 30, "example-panel", "Panel changed")
	if !titles.gate.Suspended() {
		t.Fatal("title change ended the handoff")
	}
	show(3, 40, "example-panel", "Another panel")
	if titles.gate.Suspended() {
		t.Fatal("foreground change kept the previous handoff")
	}
}

func TestIgnoringNeverMatchesCthulhuWindows(t *testing.T) {
	live := &liveSettings{}
	live.setIgnoredApplications([]string{"Cthulhu Preferences"})
	if live.ignoresApplication("Cthulhu Preferences") || live.ignoresApplication("") {
		t.Fatal("reader ignores its own windows")
	}
	if (*liveSettings)(nil).ignoresApplication("Example") {
		t.Fatal("missing settings ignore an application")
	}
}

func TestApplicationPreferencesIgnoreOneApplication(t *testing.T) {
	ctx := context.Background()
	store, err := config.NewStore(filepath.Join(t.TempDir(), "settings.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(config.DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	global, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), global, nil)
	worker.live = &liveSettings{}
	apply := func(application string, ignore bool) {
		t.Helper()
		if !worker.beginEdit(ctx, application) {
			t.Fatal("preferences did not open")
		}
		next := worker.editing
		next.IgnoreApplication = ignore
		if response := worker.applyNext(ctx, next, true, true); !response.Accepted || !response.Close {
			t.Fatalf("apply rejected: %+v", response)
		}
		worker.editingActive = false
	}
	restarted := func() *liveSettings {
		t.Helper()
		live := &liveSettings{}
		if err := loadIgnoredApplications(live, store.Path()); err != nil {
			t.Fatal(err)
		}
		return live
	}
	apply("Example Game", true)
	if !worker.live.ignoresApplication("Example Game") || !restarted().ignoresApplication("Example Game") {
		t.Fatal("ignored application was not published and saved")
	}
	apply("", true)
	if worker.globalSettings.IgnoreApplication || worker.live.ignoresApplication("Example Editor") {
		t.Fatal("global preferences ignored every application")
	}
	apply("Example Game", false)
	if worker.live.ignoresApplication("Example Game") || restarted().ignoresApplication("Example Game") {
		t.Fatal("application could not be restored")
	}
}
