// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/presentation"
	"git.stormux.org/storm/cthulhu/internal/review"
	"git.stormux.org/storm/cthulhu/internal/sound"
)

func TestCaretTextErrorsUseSpokenRangeAndSoundFallback(t *testing.T) {
	for _, intent := range []input.Intent{input.WordIntent, input.LineIntent} {
		for _, mode := range []string{"sound_only", "sound_and_speech", "speech_only"} {
			for _, editable := range []bool{true, false} {
				settings := config.DefaultSettings()
				settings.RoleSoundPresentation = mode
				options := presentationSettingsFromConfig(settings, true)
				queue := &fakeSpeechQueue{spoken: make(chan string, 1), requests: make(chan speechRequest, 1)}
				state := &eventLoopState{presentationOptions: options}
				browser := &browserModeController{ready: true, document: atspi.NewObjectID(":1.42", "/doc")}
				presenter := eventPresenter{state: state, logger: slog.New(slog.DiscardHandler), speech: queue, browser: browser}
				source := atspi.Snapshot{BusName: ":1.42", Path: "/editor", Role: "text", Editable: editable,
					Text: "Correct qzxqzxabc they is", CaretWord: "qzxqzxabc", TextCaretKnown: true,
					BrailleLine: "Correct qzxqzxabc they is", CaretWordStart: 8, CaretWordEnd: 17,
					TextAttributeRuns: []atspi.TextAttributeRun{
						{Start: 0, End: 8, Values: map[string]string{}},
						{Start: 8, End: 17, Values: map[string]string{"invalid": "spelling"}},
						{Start: 17, End: 24, Values: map[string]string{"invalid": "grammar"}},
					}}
				presenter.speak(atspi.NewEvent(atspi.CaretEvent, source), intent)
				if len(queue.requests) != 1 {
					t.Fatalf("no %v presentation in %s editable=%v", intent, mode, editable)
				}
				request := <-queue.requests
				if strings.Contains(request.Text, "misspelled") != (mode != "sound_only") {
					t.Fatalf("%s: %+v", mode, request)
				}
				if strings.Contains(request.Text, "grammar error") != (intent == input.LineIntent) {
					t.Fatalf("wrong range: %+v", request)
				}
				if (len(request.Sound) != 0) != (mode != "speech_only") {
					t.Fatalf("%s cues: %v", mode, request.Sound)
				}
				if !strings.Contains(request.FallbackText, "misspelled") {
					t.Fatalf("missing fallback: %+v", request)
				}
				fallbackQueue := &fakeSpeechQueue{spoken: make(chan string, 1), requests: make(chan speechRequest, 1)}
				outputQueue{speech: fallbackQueue, sounds: rejectingSound{}}.Enqueue(request)
				if fallback := <-fallbackQueue.requests; !strings.Contains(fallback.Text, "misspelled") {
					t.Fatal("rejected cue lost speech", fallback)
				}
			}
		}
	}
}

func TestReadAllProofingSoundWaitsForItsLineAndFallsBack(t *testing.T) {
	for _, accepted := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		queue := &fakeSpeechQueue{spoken: make(chan string, 1), requests: make(chan speechRequest, 1)}
		options := presentation.DefaultOptions()
		options.EnableSound, options.PlaySoundForState = true, true
		options.RoleSoundPresentation = "sound_only"
		clean := atspi.Snapshot{BusName: ":1.42", Path: "/clean", Role: "text"}
		incorrect := atspi.Snapshot{BusName: ":1.42", Path: "/incorrect", Role: "text", Misspelled: true, GrammarError: true}
		presentReadAllResult(slog.New(slog.DiscardHandler), queue, review.Result{
			ReadAllContext: ctx, ReadAllLines: []atspi.DocumentLine{
				{Contents: []atspi.DocumentContent{{Snapshot: clean, Text: "Clean line."}}},
				{Contents: []atspi.DocumentContent{{Snapshot: incorrect, Text: "Incorrect line."}}},
			}}, options)
		request := <-queue.requests
		if len(request.ReadAll) < 2 {
			t.Fatal("missing reading parts", request)
		}
		speaker := &PauseWaitSpeaker{}
		played := 0
		request.soundOutput = func(cues []sound.Cue) bool {
			if len(speaker.parts) == 0 || speaker.parts[0] != "Clean line." {
				t.Fatal("sound preceded earlier line", speaker.parts)
			}
			if len(cues) != 1 || cues[0].Name != "misspelled" {
				t.Fatal("wrong cues", cues)
			}
			played++
			return accepted
		}
		worker := newSpeechWorker(slog.New(slog.DiscardHandler), speaker)
		if err := worker.deliver(ctx, request); err != nil {
			t.Fatal(err)
		}
		text := strings.Join(speaker.parts, " ")
		if played != 1 || strings.Contains(text, "misspelled") == accepted || !strings.Contains(text, "grammar error") {
			t.Fatalf("accepted=%v played=%d text=%q", accepted, played, text)
		}
		cancel()
		if err := worker.deliver(ctx, request); err != context.Canceled || played != 1 {
			t.Fatalf("canceled reading played a cue: %v %d", err, played)
		}
	}
}

func TestProofingAttributeChangesReportOnlyOwnedWord(t *testing.T) {
	for _, mode := range []string{"sound_only", "sound_and_speech", "speech_only"} {
		queue := &fakeSpeechQueue{spoken: make(chan string, 8), requests: make(chan speechRequest, 8)}
		options := presentation.DefaultOptions()
		options.EnableSound, options.PlaySoundForState, options.RoleSoundPresentation = true, true, mode
		id := atspi.NewObjectID(":1.42", "/editor")
		state := &eventLoopState{focusedID: id, presentationOptions: options}
		presenter := eventPresenter{state: state, logger: slog.New(slog.DiscardHandler), speech: queue}
		source := atspi.Snapshot{BusName: id.BusName, Path: id.Path, Role: "entry", Editable: true,
			Name: "Editor label", Text: "Unrelated full line", CaretWordStart: 8, CaretWordEnd: 17, Misspelled: true}
		event := atspi.NewEvent(atspi.TextAttributesChangedEvent, source)
		presenter.speak(event)
		request := <-queue.requests
		if request.Text != map[string]string{"sound_only": "", "sound_and_speech": "misspelled", "speech_only": "misspelled"}[mode] {
			t.Fatalf("%s text = %q", mode, request.Text)
		}
		if mode == "sound_only" && request.FallbackText != "misspelled" || (len(request.Sound) != 0) != (mode != "speech_only") {
			t.Fatalf("bad fallback/cues: %+v", request)
		}
		presenter.speak(event)
		if len(queue.requests) != 0 {
			t.Fatal("repeated formatting replayed indicator")
		}
		event.Source.CaretWordStart, event.Source.CaretWordEnd = 20, 29
		presenter.speak(event)
		if len(queue.requests) != 1 {
			t.Fatal("distinct word suppressed without key echo")
		}
		<-queue.requests
		event.Source.Misspelled = false
		presenter.speak(event)
		if len(queue.requests) != 0 {
			t.Fatal("clean formatting spoke text")
		}
		event.Source.Misspelled = true
		presenter.speak(event)
		if len(queue.requests) != 1 {
			t.Fatal("corrected and re-marked word suppressed")
		}
		<-queue.requests
		event.Source.Path = "/background"
		presenter.speak(event)
		if len(queue.requests) != 0 {
			t.Fatal("background proofing was announced")
		}
		event.Source.Path, event.Source.Role = id.Path, "password text"
		presenter.speak(event)
		if len(queue.requests) != 0 {
			t.Fatal("password proofing was announced")
		}
	}
}
