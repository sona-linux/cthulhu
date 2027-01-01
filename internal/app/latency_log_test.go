// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version.
//
// This program is distributed in the hope that it will be useful, but WITHOUT
// ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for
// more details.
//
// You should have received a copy of the GNU General Public License along with
// this program. If not, see <https://www.gnu.org/licenses/gpl-3.0.html>.

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

func timingAttributeMap(t *testing.T, attributes []any) map[string]any {
	t.Helper()
	if len(attributes)%2 != 0 {
		t.Fatalf("attributes are not key/value pairs: %v", attributes)
	}
	values := make(map[string]any, len(attributes)/2)
	for index := 0; index < len(attributes); index += 2 {
		values[attributes[index].(string)] = attributes[index+1]
	}
	return values
}

func TestSpeechTimingAttributesReportQueueWaitAndKeyPress(t *testing.T) {
	worker := newSpeechWorker(slog.New(slog.DiscardHandler), nil)
	now := time.Now()
	if values := timingAttributeMap(t, worker.speechTimingAttributes(speechRequest{}, now)); len(values) != 0 {
		t.Fatalf("unknown times produced attributes: %v", values)
	}
	worker.NoteKeyPress(now.Add(-30 * time.Millisecond))
	request := speechRequest{enqueuedAt: now.Add(-20 * time.Millisecond), dequeuedAt: now.Add(-15 * time.Millisecond)}
	values := timingAttributeMap(t, worker.speechTimingAttributes(request, now))
	if values["queue_wait"] != 5*time.Millisecond {
		t.Fatalf("queue_wait = %v", values["queue_wait"])
	}
	if values["since_key_press"] != 30*time.Millisecond {
		t.Fatalf("since_key_press = %v", values["since_key_press"])
	}
	if values["key_press_sequence"] != uint64(1) {
		t.Fatalf("key_press_sequence = %v", values["key_press_sequence"])
	}
	if values["delivery_elapsed"] != 15*time.Millisecond {
		t.Fatalf("delivery_elapsed = %v", values["delivery_elapsed"])
	}
	later := timingAttributeMap(t, worker.speechTimingAttributes(request, now.Add(time.Second)))
	if later["queue_wait"] != values["queue_wait"] || later["delivery_elapsed"] != 1015*time.Millisecond {
		t.Fatalf("later chunk timing = %v", later)
	}
	worker.NoteKeyPress(now.Add(time.Millisecond))
	concurrent := timingAttributeMap(t, worker.speechTimingAttributes(request, now))
	if concurrent["since_key_press"] != time.Duration(0) || concurrent["key_press_sequence"] != uint64(2) {
		t.Fatalf("concurrent key timing = %v", concurrent)
	}
}

func TestSpeechWorkerEnqueueRecordsAdmissionTime(t *testing.T) {
	worker := newSpeechWorker(slog.New(slog.DiscardHandler), nil)
	worker.running = true
	before := time.Now()
	worker.Enqueue(speechRequest{Text: "Placeholder", Cause: "test"})
	if len(worker.pending) != 1 {
		t.Fatalf("pending = %d, want 1", len(worker.pending))
	}
	if worker.pending[0].enqueuedAt.Before(before) {
		t.Fatalf("enqueuedAt %v is before admission %v", worker.pending[0].enqueuedAt, before)
	}
	request, ok := worker.next()
	if !ok || request.dequeuedAt.Before(request.enqueuedAt) || request.dequeuedAt.After(time.Now()) {
		t.Fatalf("invalid dequeue time: %v (admitted %v), ok=%v", request.dequeuedAt, request.enqueuedAt, ok)
	}
}

type timingSpeaker struct{ fakeSpeaker }

func (speaker *timingSpeaker) SpeakAndWait(ctx context.Context, text string, began func()) error {
	if began != nil {
		began()
	}
	return speaker.Speak(ctx, text)
}

func (speaker *timingSpeaker) SpeakVoiceAndWait(ctx context.Context, text, _ string, began func()) error {
	return speaker.SpeakAndWait(ctx, text, began)
}

func (speaker *timingSpeaker) speakUninterruptible(ctx context.Context, text string) error {
	return speaker.Speak(ctx, text)
}

func TestSpeechBackendTimingCoversDeliveryPaths(t *testing.T) {
	for _, test := range []struct {
		name        string
		request     speechRequest
		completion  bool
		waitsForEnd bool
		calls       int
	}{
		{name: "chunks", request: speechRequest{Chunks: []string{"First", "Second"}}, calls: 2},
		{name: "read all", request: speechRequest{ReadAll: []readAllPart{{Text: "First"}, {Text: "Second"}}}, completion: true, waitsForEnd: true, calls: 2},
		{name: "confirmation", request: speechRequest{Text: "Confirm", Confirmation: true}, completion: true, waitsForEnd: true, calls: 1},
		{name: "await end", request: speechRequest{Text: "Wait", AwaitEnd: true}, completion: true, waitsForEnd: true, calls: 1},
		{name: "await fallback", request: speechRequest{Text: "Wait", AwaitEnd: true}, calls: 1},
		{name: "uninterruptible", request: speechRequest{Text: "Message", Uninterruptible: true}, completion: true, waitsForEnd: true, calls: 1},
		{name: "key echo", request: speechRequest{Text: "right", Cause: "key-echo"}, completion: true, waitsForEnd: true, calls: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			speaker := &fakeSpeaker{spoken: make(chan string, test.calls)}
			var backend Speaker = speaker
			if test.completion {
				backend = &timingSpeaker{fakeSpeaker: *speaker}
			}
			worker := newSpeechWorker(slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug})), backend)
			if err := worker.deliver(t.Context(), test.request); err != nil {
				t.Fatal(err)
			}
			calls := 0
			decoder := json.NewDecoder(&output)
			for {
				var record map[string]any
				if err := decoder.Decode(&record); errors.Is(err, io.EOF) {
					break
				} else if err != nil {
					t.Fatal(err)
				}
				if record["msg"] != "speech backend returned" {
					continue
				}
				calls++
				if record["waits_for_end"] != test.waitsForEnd || record["error"] != false || record["duration"] == nil {
					t.Fatalf("backend timing = %v", record)
				}
			}
			if calls != test.calls || len(speaker.spoken) != test.calls {
				t.Fatalf("timing records=%d, spoken=%d, want %d", calls, len(speaker.spoken), test.calls)
			}
		})
	}
}

func TestSpeechBackendTimingPreservesErrors(t *testing.T) {
	for _, level := range []slog.Level{slog.LevelDebug, slog.LevelInfo} {
		var output bytes.Buffer
		worker := newSpeechWorker(slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: level})), nil)
		calls := 0
		want := errors.New("backend unavailable")
		err := worker.timeSpeechBackend(t.Context(), speechRequest{}, true, func() error { calls++; return want })
		if err != want || calls != 1 {
			t.Fatalf("backend result = %v, calls = %d", err, calls)
		}
		if level == slog.LevelDebug && !strings.Contains(output.String(), `"error":true`) {
			t.Fatalf("missing failure timing: %s", &output)
		}
		if level == slog.LevelInfo && output.Len() != 0 {
			t.Fatalf("timing logged above debug: %s", &output)
		}
	}
}

func TestGatedSpeechForwardsKeyPressWhileLocked(t *testing.T) {
	worker := newSpeechWorker(slog.New(slog.DiscardHandler), nil)
	gate := newFocusGate(nil)
	gate.secure.Store(true)
	gatedSpeech{speech: worker, gate: gate}.NoteKeyPress(time.Now())
	if _, sequence := worker.keyPresses.latest(); sequence != 1 {
		t.Fatalf("key press sequence = %d, want 1", sequence)
	}
}

func TestAccessibilityEventTimingLogsStages(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug}))
	handled := time.Now()
	event := atspi.Event{Type: atspi.FocusEvent, Captured: handled.Add(-2 * time.Millisecond), SnapshotDuration: time.Millisecond}
	logAccessibilityEventTiming(logger, event, handled)
	for _, field := range []string{"accessibility event timing", "queue_wait=2ms", "snapshot_duration=1ms", "handling_duration="} {
		if !strings.Contains(output.String(), field) {
			t.Fatalf("log %q lacks %q", output.String(), field)
		}
	}

	output.Reset()
	quiet := slog.New(slog.NewTextHandler(&output, &slog.HandlerOptions{Level: slog.LevelInfo}))
	logAccessibilityEventTiming(quiet, event, handled)
	if output.Len() != 0 {
		t.Fatalf("timing logged above debug level: %q", output.String())
	}
}
