// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/speech"
)

// retuneServer records each connection's commands and reports server defaults.
type retuneServer struct {
	mu       sync.Mutex
	commands map[int][]string
}

func newRetuneServer(t *testing.T) (string, *retuneServer) {
	t.Helper()
	return newRetuneServerWithHook(t, nil)
}

func newRetuneServerWithHook(t *testing.T, hook func(string) string) (string, *retuneServer) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "speech.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &retuneServer{commands: make(map[int][]string)}
	var handlers sync.WaitGroup
	var connections []net.Conn
	var connectionsMutex sync.Mutex
	accepted := make(chan struct{})
	go func() {
		defer close(accepted)
		for id := 1; ; id++ {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			connectionsMutex.Lock()
			connections = append(connections, conn)
			connectionsMutex.Unlock()
			handlers.Add(1)
			go func(id int) {
				defer handlers.Done()
				defer conn.Close()
				reader := bufio.NewReader(conn)
				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					command := strings.TrimSpace(line)
					server.mu.Lock()
					server.commands[id] = append(server.commands[id], command)
					server.mu.Unlock()
					response := "200 OK\r\n"
					switch command {
					case "HISTORY GET CLIENT_ID":
						response = fmt.Sprintf("245-%d\r\n245 OK\r\n", id)
					case "GET RATE":
						response = "251-50\r\n251 OK GET RETURNED\r\n"
					case "GET LANGUAGE":
						response = "251-en\r\n251 OK GET RETURNED\r\n"
					case "GET VOICE_TYPE":
						response = "251-MALE1\r\n251 OK GET RETURNED\r\n"
					case "SPEAK":
						for {
							text, err := reader.ReadString('\n')
							if err != nil {
								return
							}
							if text == ".\r\n" {
								break
							}
						}
						response = "230 OK\r\n200 QUEUED\r\n"
					}
					if hook != nil {
						if override := hook(command); override != "" {
							response = override
						}
					}
					if _, err := conn.Write([]byte(response)); err != nil {
						return
					}
				}
			}(id)
		}
	}()
	t.Cleanup(func() {
		listener.Close()
		<-accepted
		connectionsMutex.Lock()
		for _, conn := range connections {
			conn.Close()
		}
		connectionsMutex.Unlock()
		handlers.Wait()
	})
	return path, server
}

func (server *retuneServer) snapshot() map[int][]string {
	server.mu.Lock()
	defer server.mu.Unlock()
	copied := make(map[int][]string, len(server.commands))
	for id, commands := range server.commands {
		copied[id] = append([]string(nil), commands...)
	}
	return copied
}

// An application profile with its own voice family switches back to a global
// voice without one. Speech queued before the switch must not be cancelled.
func TestConfiguredSpeakerRetuneKeepsQueuedSpeech(t *testing.T) {
	path, server := newRetuneServer(t)
	rate, pitch, gain := 82.0, 0.0, 40.0
	application := config.DefaultSettings()
	application.SpeechOutputModule = "rhvoice"
	application.DefaultVoice = config.Voice{Rate: &rate, AveragePitch: &pitch, Gain: &gain,
		Family: &config.VoiceFamily{Name: "Lyubov", Lang: "en"}}
	global := application
	globalRate := 80.0
	global.DefaultVoice = config.Voice{Rate: &globalRate, AveragePitch: &pitch, Gain: &gain}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	speaker := newConfiguredSpeaker(path, application)
	if err := speaker.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	defer speaker.Close(context.Background())
	if err := speaker.Speak(ctx, "New Tab - Brave"); err != nil {
		t.Fatal(err)
	}
	before := len(server.snapshot())
	if err := speaker.RetuneConfiguration(ctx, global); err != nil {
		t.Fatal(err)
	}
	if err := speaker.Speak(ctx, "Address and search bar"); err != nil {
		t.Fatal(err)
	}

	commands := server.snapshot()
	for id, history := range commands {
		for _, command := range history {
			if strings.HasPrefix(command, "CANCEL") {
				t.Errorf("connection %d received %s during an automatic switch", id, command)
			}
		}
	}
	// Connections opened by the retune may only read server defaults; speech
	// stays on its original connection.
	for id := before + 1; id <= len(commands); id++ {
		for _, command := range commands[id] {
			if !strings.HasPrefix(command, "GET ") && command != "SET SELF CLIENT_NAME cthulhu:cthulhu:main" {
				t.Fatalf("retune connection %d sent %q; only default probes may connect", id, command)
			}
		}
	}
	speaking := strings.Join(commands[1], "|")
	if !strings.Contains(speaking, "SPEAK|SET SELF PUNCTUATION") {
		t.Fatalf("retune did not follow the queued utterance on the speaking connection: %s", speaking)
	}
	for _, command := range []string{"SET SELF RATE 80", "SET SELF VOICE_TYPE MALE1", "SET SELF LANGUAGE en|SET SELF OUTPUT_MODULE rhvoice"} {
		if !strings.Contains(speaking, command) {
			t.Fatalf("speaking connection missing %q: %s", command, speaking)
		}
	}
	if !strings.HasSuffix(speaking, "SET SELF VOICE_TYPE MALE1|SPEAK") {
		t.Fatalf("later speech did not use the retuned voice: %s", speaking)
	}
}

type recordingSpeechUpdater struct {
	calls     []string
	retuneErr error
}

func (updater *recordingSpeechUpdater) UpdateSettings(context.Context, speech.Settings) error {
	updater.calls = append(updater.calls, "update-settings")
	return nil
}

func (updater *recordingSpeechUpdater) UpdateConfiguration(context.Context, config.Settings) error {
	updater.calls = append(updater.calls, "reconnect")
	return nil
}

func (updater *recordingSpeechUpdater) RetuneConfiguration(context.Context, config.Settings) error {
	updater.calls = append(updater.calls, "retune")
	return updater.retuneErr
}

func TestApplicationSwitchRetunesAndExplicitChangeReconnects(t *testing.T) {
	for _, test := range []struct {
		name      string
		change    speechChange
		retuneErr error
		want      string
	}{
		{"application switch", speechChangeAutomatic, nil, "retune"},
		{"application switch needing new connections", speechChangeAutomatic, speech.ErrRetuneNeedsReconnect, "retune,reconnect"},
		{"explicit preferences change", speechChangeExplicit, nil, "reconnect"},
	} {
		t.Run(test.name, func(t *testing.T) {
			settings := config.DefaultSettings()
			updater := &recordingSpeechUpdater{retuneErr: test.retuneErr}
			worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, updater)
			next := settings
			rate := 30.0
			next.DefaultVoice.Rate = &rate
			if err := worker.applyRuntime(context.Background(), next, test.change); err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(updater.calls, ","); got != test.want {
				t.Fatalf("speech backend calls = %s, want %s", got, test.want)
			}
		})
	}
}

func TestEchoSpeakerRetuneRejectsChangedVoiceKinds(t *testing.T) {
	path, _ := newRetuneServer(t)
	settings := config.DefaultSettings()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	speaker := newEchoSpeaker(path, settings)
	if err := speaker.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	defer speaker.Close(context.Background())
	next := settings
	rate := 20.0
	next.SystemVoice = config.Voice{Rate: &rate}
	if err := speaker.RetuneConfiguration(ctx, next); !errors.Is(err, speech.ErrRetuneNeedsReconnect) {
		t.Fatalf("adding a system voice returned %v, want ErrRetuneNeedsReconnect", err)
	}
}

func TestAutomaticSpeechFailureRestoresAllVoices(t *testing.T) {
	testAutomaticSpeechRestoration(t, false)
}

func TestAutomaticSpeechCancellationRestoresAllVoices(t *testing.T) {
	testAutomaticSpeechRestoration(t, true)
}

func testAutomaticSpeechRestoration(t *testing.T, cancelOnReject bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var mu sync.Mutex
	candidateRates := 0
	path, server := newRetuneServerWithHook(t, func(command string) string {
		mu.Lock()
		defer mu.Unlock()
		if command == "SET SELF RATE 30" {
			candidateRates++
			if candidateRates > 1 {
				if cancelOnReject {
					cancel()
				}
				return "500 REJECTED\r\n"
			}
		}
		return ""
	})
	oldRate := 10.0
	settings := config.DefaultSettings()
	settings.DefaultVoice.Rate = &oldRate
	speaker := newConfiguredSpeaker(path, settings)
	if err := speaker.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	defer speaker.Close(context.Background())
	worker := newPreferencesWorker(slog.New(slog.DiscardHandler), settings, speaker)
	next := settings
	newRate := 30.0
	next.DefaultVoice.Rate = &newRate
	if err := worker.applyRuntime(ctx, next, speechChangeAutomatic); err == nil {
		t.Fatal("expected rejected automatic change")
	}
	recoveredCtx, recoveredCancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer recoveredCancel()
	for _, kind := range []string{"default", "uppercase"} {
		if err := speaker.SpeakVoice(recoveredCtx, "after failed change", kind); err != nil {
			t.Fatal(err)
		}
	}
	for id, history := range server.snapshot() {
		lastRate := ""
		for _, command := range history {
			if strings.HasPrefix(command, "SET SELF RATE ") {
				lastRate = strings.TrimPrefix(command, "SET SELF RATE ")
			}
			if command == "SPEAK" && lastRate != "10" {
				t.Errorf("connection %d speaks at rate %s after rejected change; worker stores rate %.0f", id, lastRate, *worker.settings.DefaultVoice.Rate)
			}
		}
	}
	if candidateRates < 2 || !cancelOnReject && candidateRates < 3 {
		t.Fatal("fixture did not exercise partial retune and failed replacement")
	}
}
