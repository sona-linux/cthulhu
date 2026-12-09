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
	"context"
	"log/slog"
	"sync"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// keyPressClock remembers when Cthulhu last received a key press, so debug
// logs can report how long spoken feedback took after it. It has its own
// mutex because delivery logging runs with and without the worker mutex.
// Times keep the monotonic clock reading and never leave this process.
type keyPressClock struct {
	mutex    sync.Mutex
	last     time.Time
	sequence uint64
}

func (clock *keyPressClock) note(at time.Time) {
	clock.mutex.Lock()
	clock.last = at
	clock.sequence++
	clock.mutex.Unlock()
}

func (clock *keyPressClock) latest() (time.Time, uint64) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	return clock.last, clock.sequence
}

// NoteKeyPress records a key press as it arrives from the input listener,
// before any gate, echo or interruption decision.
func (worker *speechWorker) NoteKeyPress(at time.Time) {
	worker.keyPresses.note(at)
}

// speechTimingAttributes describes how long an utterance waited before it
// was handed to the speech backend. queue_wait ends at dequeue, while
// delivery_elapsed includes earlier chunks, context and playback in this request;
// since_key_press covers everything after the most recent key press,
// including AT-SPI delivery, debounce delays and presentation. An utterance
// unrelated to typing still reports the time since the last key. These values
// do not establish which key, if any, caused an utterance.
func (worker *speechWorker) speechTimingAttributes(request speechRequest, now time.Time) []any {
	attributes := make([]any, 0, 8)
	if !request.dequeuedAt.IsZero() {
		attributes = append(attributes, "delivery_elapsed", now.Sub(request.dequeuedAt))
		if !request.enqueuedAt.IsZero() {
			attributes = append(attributes, "queue_wait", request.dequeuedAt.Sub(request.enqueuedAt))
		}
	}
	if last, sequence := worker.keyPresses.latest(); !last.IsZero() {
		// Input can update the clock between the caller's timestamp and this
		// read. A concurrent press must not produce a negative latency.
		attributes = append(attributes, "since_key_press", max(time.Duration(0), now.Sub(last)), "key_press_sequence", sequence)
	}
	return attributes
}

// timeSpeechBackend measures each backend call without changing its completion
// or cancellation contract. Disabled debug logging adds no clock reads here.
func (worker *speechWorker) timeSpeechBackend(ctx context.Context, request speechRequest, waitsForEnd bool, speak func() error) error {
	if !worker.logger.Enabled(ctx, slog.LevelDebug) {
		return speak()
	}
	sent := time.Now()
	err := speak()
	worker.logger.DebugContext(ctx, "speech backend returned", "cause", request.Cause,
		"generation", request.deliveryGeneration, "duration", time.Since(sent),
		"waits_for_end", waitsForEnd, "error", err != nil)
	return err
}

// logAccessibilityEventTiming reports where one AT-SPI event spent its time:
// snapshot_duration on the AT-SPI thread, queue_wait between the adapter and
// the event loop, and handling_duration in presentation. Speech produced by
// the event is logged separately when it reaches the backend.
func logAccessibilityEventTiming(logger *slog.Logger, event atspi.Event, handled time.Time) {
	if logger == nil || !logger.Enabled(context.Background(), slog.LevelDebug) {
		return
	}
	attributes := []any{
		"type", event.Type,
		"role", event.Source.Role,
		"application", event.Source.ApplicationName,
		"snapshot_duration", event.SnapshotDuration,
		"handling_duration", time.Since(handled),
	}
	if !event.Captured.IsZero() {
		attributes = append(attributes, "queue_wait", handled.Sub(event.Captured))
	}
	logger.Debug("accessibility event timing", attributes...)
}
