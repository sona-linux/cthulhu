package app

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
)

type bypassTestCommands struct {
	fakeCommands
	bypassed atomic.Bool
	changes  chan bool
}

func (keys *bypassTestCommands) SetCommandBypass(active bool) {
	keys.bypassed.Store(active)
	if keys.changes != nil {
		keys.changes <- active
	}
}

func TestCommandBypassLifetime(t *testing.T) {
	keys := &bypassTestCommands{}
	bypass := newFocusGate(keys).bypass
	bypass.observeForeground(xorg.Foreground{Known: true, Window: 1, PID: 100})
	bypass.observeApplication(":1.10")
	if bypass.toggle() != "Cthulhu command keys off." || !keys.bypassed.Load() {
		t.Fatal("bypass did not enable")
	}
	bypass.observeForeground(xorg.Foreground{})
	bypass.observeForeground(xorg.Foreground{Known: true, Window: 2, PID: 100})
	bypass.observeApplication(":1.11")
	if !bypass.enabled() {
		t.Fatal("same application window or browser process ended bypass")
	}
	bypass.observeForeground(xorg.Foreground{Known: true, Window: 2})
	bypass.observeForeground(xorg.Foreground{Known: true, Window: 3, PID: 200})
	if bypass.enabled() || keys.bypassed.Load() {
		t.Fatal("application switch did not restore commands")
	}
	bypass.toggle()
	bypass.observeForeground(xorg.Foreground{Known: true})
	if bypass.enabled() {
		t.Fatal("leaving foreground retained bypass")
	}
	bypass.observeApplication(":1.20")
	bypass.toggle()
	bypass.observeApplication(":1.21")
	if bypass.enabled() {
		t.Fatal("accessible application switch retained bypass without PID")
	}
	bypass.toggle()
	if bypass.toggle() != "Cthulhu command keys on." || keys.bypassed.Load() {
		t.Fatal("second toggle did not restore commands")
	}
	bypass.toggle()
	bypass.restore()
	if bypass.enabled() || keys.bypassed.Load() {
		t.Fatal("lifecycle reset retained bypass")
	}
}

func TestCommandBypassRestoresForInaccessibleApplication(t *testing.T) {
	adapter := &foregroundAdapter{fakeAdapter: fakeAdapter{events: make(chan atspi.Event, 4)}, changes: make(chan struct{}, 1)}
	state := atspi.ForegroundState{Client: xorg.Foreground{Known: true, Window: 10, PID: 100}, Epoch: 1}
	adapter.state.Store(&state)
	keys := &bypassTestCommands{changes: make(chan bool, 4)}
	gate := newFocusGate(keys)
	speech := &fakeSpeechQueue{spoken: make(chan string, 4)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		processEventsWithInput(ctx, slog.New(slog.DiscardHandler), speech, adapter, nil, nil, 0, nil, nil, gate, nil)
	}()
	defer func() { cancel(); <-done }()
	focus := ownerEvent(atspi.WindowActivatedEvent, ":1.10", "/window", "/button")
	focus.Source.Name, focus.Source.Role, focus.Foreground = "Current", "push button", state
	adapter.events <- focus
	expectActivationSpeech(t, speech.spoken, "Current, push button")
	gate.bypass.toggle()
	<-keys.changes
	next := atspi.ForegroundState{Client: xorg.Foreground{Known: true, Window: 20, PID: 200}, Epoch: 2}
	adapter.state.Store(&next)
	adapter.changes <- struct{}{}
	select {
	case active := <-keys.changes:
		if active {
			t.Fatal("new application retained bypass")
		}
	case <-time.After(time.Second):
		t.Fatal("foreground switch without accessibility did not restore commands")
	}
}

func TestCommandBypassDispatchKeepsSpeechAndBraille(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	keys := &bypassTestCommands{fakeCommands: fakeCommands{commands: make(chan input.CommandEvent, 8)}}
	gate := newFocusGate(keys)
	spoken := &modeTestSpeaker{spoken: make(chan string, 8)}
	worker := newSpeechWorker(slog.New(slog.DiscardHandler), spoken)
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer worker.Stop(context.Background())
	display := &modeTestBraille{messages: make(chan string, 8)}
	live := &liveSettings{}
	live.Store(config.DefaultSettings())
	output := outputQueue{speech: worker, braille: display, live: live}
	requests := make(chan input.Command, 8)
	done := make(chan error, 1)
	go func() {
		done <- (commandRuntime{logger: slog.New(slog.DiscardHandler), commands: keys, focusGate: gate,
			speechOutput: output, live: live, reviewRequests: requests}).run(ctx)
	}()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	checkOutput := func(want string) {
		t.Helper()
		for _, messages := range []chan string{spoken.spoken, display.messages} {
			select {
			case got := <-messages:
				if got != want {
					t.Fatalf("output = %q, want %q", got, want)
				}
			case <-time.After(time.Second):
				t.Fatal("missing speech or braille")
			}
		}
	}
	keys.commands <- input.CommandEvent{Command: input.ToggleCommandBypass}
	checkOutput("Cthulhu command keys off.")
	keys.commands <- input.CommandEvent{Command: input.PresentCurrentLine}
	keys.commands <- input.CommandEvent{Command: input.Quit}
	gatedSpeech{speech: output, gate: gate}.Enqueue(speechRequest{Text: "Focused control", Role: "system", Cause: "focus"})
	checkOutput("Focused control")
	keys.commands <- input.CommandEvent{Command: input.ToggleCommandBypass}
	checkOutput("Cthulhu command keys on.")
	select {
	case command := <-requests:
		t.Fatalf("bypassed command dispatched: %s", command)
	default:
	}
	keys.commands <- input.CommandEvent{Command: input.PresentCurrentLine}
	select {
	case <-requests:
	case <-time.After(time.Second):
		t.Fatal("restored command did not dispatch")
	}
}
