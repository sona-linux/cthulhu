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
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/sound"
	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

// speechQueueCapacity bounds work retained while the speech backend is slow.
// Requests remain FIFO. On overflow, the oldest pending request is discarded
// so that current focus is favored, and the loss is reported without content.
const speechQueueCapacity = 64

type speechRequest struct {
	origin      speechOrigin
	observation *tentacle.RemoteSpeechOutput // Captured at admission, never refreshed during delivery.

	presentationGeneration *uint64 // Checked under the speech owner mutex.
	presentationRevision   *uint64

	InterruptDuringHandoff bool // Desktop speech remains keyboard-interruptible in the delegated terminal.

	Window             atspi.ObjectID
	IntroducesWindow   bool
	ReadAll            []readAllPart
	soundOutput        func([]sound.Cue) bool // Bound by outputQueue; called only as reading reaches a part.
	CustomEcho         bool
	PhoneticHint       bool // Eligible character navigation; gated by input and reading settings.
	Character          bool
	VoiceType          string
	Line               *speechLine
	Context            []atspi.Snapshot
	ResetContext       bool     // Silently discard browse context outside browse mode.
	Spelling           []string // One cancellable queue item, with separate letter utterances.
	SpellingVoices     []string
	SpellingWords      []bool // Parts of Spelling spoken as words among the letters.
	Sound              []sound.Cue
	Chunks             []string // Presentation pause boundaries; one cancellable queue item.
	FallbackChunks     []string
	Text               string
	FallbackText       string
	Role               string
	Cause              string
	Append             bool
	continuesChunk     bool // A later chunk of the same utterance.
	ClipboardTimestamp uint32
	BypassFocusGate    bool
	ExcludeFromHistory bool
	ForceSpeech        bool // Only the speech-mode announcement bypasses the mode.
	Confirmation       bool // Wait for speech completion before automatic output.
	AwaitEnd           bool // Stay active through END/CANCEL so Speaking covers its audio.
	Uninterruptible    bool // Accepted tentacle message; ordinary input cannot cancel it.
	confirmationID     uint64
	deliveryGeneration uint64
	enqueuedAt         time.Time // Set on admission; only for debug timing.
	dequeuedAt         time.Time // Set once when removed from the speech queue.
	context            context.Context
	cancel             context.CancelFunc
	result             chan error
}

type readAllPart struct {
	Sound        []sound.Cue
	FallbackText string
	Text         string
	VoiceType    string
	Line         *speechLine
	Context      []atspi.Snapshot
	Began        func()
}

// speechWorker owns the pending queue under mutex. Delivery and cancellation
// have separate goroutines and joins; activeDone and generation form their
// barrier so cancellation cannot overtake newly accepted output.
type speechWorker struct {
	remoteOutput   func() *tentacle.RemoteSpeechOutput // Owned under mutex; no runtime/output locks in callback.
	remoteLifetime context.Context                     // Local output/interruptions retire admitted incoming work.
	remoteCancel   context.CancelFunc
	remoteAfter    time.Time // Discard mailbox/assembly work admitted before local output.
	logger         *slog.Logger
	speaker        Speaker
	history        *speechHistory
	beep           func(context.Context) error
	capitalBeep    func(context.Context) error
	capitalization func() (beep, sayCap bool)
	textTransform  func(string) string
	inputActivity  func() input.Activity
	reading        func() config.ReadingSettings
	verbosity      func() int
	indentation    indentationHistory // Owned by the serialized delivery goroutine.
	speechContext  []atspi.Snapshot   // Same owner; replaced on each known navigation context.
	indentationCue func(sound.Cue)

	// Owned with speechContext by the serialized delivery goroutine.
	speechContextObservation *tentacle.RemoteSpeechOutput

	mutex              sync.Mutex
	enabled            bool
	mode               speechMode
	hintCancel         context.CancelFunc // Active phonetic delay, owned under mutex.
	beepCancel         context.CancelFunc
	pending            []speechRequest
	wake               chan struct{}
	interrupt          chan struct{}
	runDone            chan struct{}
	cancelDone         chan struct{}
	cancel             context.CancelFunc
	secure             bool
	started            bool
	running            bool
	workerContext      context.Context
	overflow           uint64
	reported           uint64
	generation         uint64
	interrupting       bool
	activeDone         chan struct{}
	startupUntil       time.Time
	readAllCancel      context.CancelFunc
	readAllTimestamp   uint32
	commandTimestamp   uint32
	lastInputTimestamp uint32
	titleWindow        atspi.ObjectID
	titleInput         titleInputPolicy
	appMessage         appMessage
	handoffSpeech      bool   // Armed by accepted desktop speech; cleared by cancellation, including after SPEAK returns.
	confirmationID     uint64 // Owned under mutex; reset on completion or user interruption.
	confirmationSerial uint64

	presentationRevision   uint64
	uninterruptibleContext context.Context
	uninterruptibleCancel  context.CancelFunc

	speakingChanges  chan struct{} // Coalesced wake for the single status consumer.
	reportedSpeaking bool          // Owned under mutex; the last state noted.

	keyPresses keyPressClock // Own lock; debug timing only.
}

func newSpeechWorker(logger *slog.Logger, speaker Speaker) *speechWorker {
	return &speechWorker{
		logger:    logger,
		speaker:   speaker,
		enabled:   true,
		wake:      make(chan struct{}, 1),
		interrupt: make(chan struct{}, 1),

		speakingChanges: make(chan struct{}, 1),
	}
}

func (worker *speechWorker) Start(ctx context.Context) error {
	worker.mutex.Lock()
	defer worker.mutex.Unlock()
	if worker.started {
		return errors.New("speech worker already started")
	}
	workerContext, cancel := context.WithCancel(ctx)
	worker.workerContext = workerContext
	worker.cancel = cancel
	worker.started = true
	worker.running = true
	worker.runDone = make(chan struct{})
	worker.cancelDone = make(chan struct{})
	go worker.run(workerContext)
	go worker.cancelActiveSpeech(workerContext)
	return nil
}

func (worker *speechWorker) Enqueue(request speechRequest) {
	worker.mutex.Lock()
	if request.presentationGeneration != nil && (*request.presentationGeneration != worker.generation ||
		request.presentationRevision == nil || *request.presentationRevision != worker.presentationRevision) {
		worker.mutex.Unlock()
		completeSpeechRequest(request, context.Canceled)
		return
	}
	if !worker.enabled {
		worker.mutex.Unlock()
		completeSpeechRequest(request, context.Canceled)
		return
	}
	// Equal millisecond timestamps can belong to the copy key and its result.
	if request.ClipboardTimestamp != 0 && worker.lastInputTimestamp != 0 && int32(request.ClipboardTimestamp-worker.lastInputTimestamp) < 0 {
		worker.mutex.Unlock()
		completeSpeechRequest(request, context.Canceled)
		return
	}
	if worker.secure && !strings.HasPrefix(request.Cause, "remote-") {
		worker.mutex.Unlock()
		completeSpeechRequest(request, context.Canceled)
		return
	}
	if request.context != nil && request.context.Err() != nil {
		worker.mutex.Unlock()
		completeSpeechRequest(request, request.context.Err())
		return
	}
	if !worker.running {
		worker.mutex.Unlock()
		completeSpeechRequest(request, errors.New("speech worker is not running"))
		return
	}
	if worker.repeatsAppMessageLocked(request) {
		worker.mutex.Unlock()
		worker.logger.Debug("skipped selection the application already announced", "cause", request.Cause, "role", request.Role)
		completeSpeechRequest(request, nil)
		return
	}
	request.observation = nil
	worker.retireRemoteSpeechLocked()
	if worker.remoteOutput != nil && exportableSpeech(request) && !worker.secure {
		request.observation = worker.remoteOutput()
	}
	request.Append = true
	// A Tentacle ticket gates admission, not the lifetime of accepted speech.
	// Passive focus changes can retire the ticket while this output finishes.
	// Fresh input still cancels through the worker generation/barrier.
	if request.presentationGeneration != nil && !request.Uninterruptible {
		request.context = worker.workerContext
	}
	if request.Confirmation {
		worker.confirmationSerial++
		request.confirmationID = worker.confirmationSerial
		worker.confirmationID = request.confirmationID
	} else if worker.confirmationID != 0 {
		request.Append = true
	}
	if worker.hasUninterruptibleLocked() {
		request.Append = true
	}
	// Pair a title with the next announcement from its window. User input
	// and explicit interruption retire this pairing; another window starts
	// normally. This queues the continuation without protecting the title
	// against navigation or estimating how long it will take to speak.
	if worker.titleWindow.Valid() && request.Window == worker.titleWindow && !request.IntroducesWindow {
		request.Append = true
	}
	worker.titleWindow = atspi.ObjectID{}
	if request.IntroducesWindow && request.Text != "" {
		worker.titleWindow = request.Window
	}
	if time.Now().Before(worker.startupUntil) && request.Cause != "startup" {
		request.Append = true
	}
	if len(worker.pending) == speechQueueCapacity {
		if worker.pending[0].confirmationID == worker.confirmationID {
			worker.confirmationID = 0
		}
		completeSpeechRequest(worker.pending[0], errors.New("speech request dropped after queue overflow"))
		copy(worker.pending, worker.pending[1:])
		worker.pending = worker.pending[:speechQueueCapacity-1]
		worker.overflow++
	}
	if request.InterruptDuringHandoff {
		worker.handoffSpeech = true
	}
	worker.titleInput.observe(request)
	request.enqueuedAt = time.Now()
	worker.presentationRevision++
	worker.pending = append(worker.pending, request)
	worker.noteSpeakingLocked()
	worker.mutex.Unlock()

	select {
	case worker.wake <- struct{}{}:
	default:
	}
}

// Speaking reports whether accepted speech is pending or still being
// delivered. Ordinary utterances leave delivery once the backend accepts
// them; AwaitEnd requests remain active until the backend reports END or
// CANCEL, so their audio is covered.
func (worker *speechWorker) Speaking() bool {
	worker.mutex.Lock()
	defer worker.mutex.Unlock()
	return worker.speakingLocked()
}

func (worker *speechWorker) speakingLocked() bool {
	return worker.running && (len(worker.pending) != 0 || worker.activeDone != nil)
}

// SpeakingChanges wakes its one consumer after Speaking may have changed.
// Wakes coalesce, so the consumer reads Speaking itself.
func (worker *speechWorker) SpeakingChanges() <-chan struct{} {
	return worker.speakingChanges
}

// noteSpeakingLocked follows every change to the pending queue, the active
// delivery or running. It never blocks: a pending wake already covers it.
func (worker *speechWorker) noteSpeakingLocked() {
	speaking := worker.speakingLocked()
	if speaking == worker.reportedSpeaking {
		return
	}
	worker.reportedSpeaking = speaking
	select {
	case worker.speakingChanges <- struct{}{}:
	default:
	}
}

func (worker *speechWorker) EnqueueAndWait(ctx context.Context, request speechRequest) error {
	worker.mutex.Lock()
	if worker.running {
		requestContext, cancelRequest := context.WithCancel(worker.workerContext)
		request.context = requestContext
		request.cancel = cancelRequest
	}
	worker.mutex.Unlock()

	request.result = make(chan error, 1)
	worker.Enqueue(request)
	stopCallerWatch := context.AfterFunc(ctx, func() {
		if request.cancel != nil {
			request.cancel()
		}
	})
	select {
	case err := <-request.result:
		if request.cancel != nil {
			request.cancel()
		}
		stopCallerWatch()
		return err
	case <-ctx.Done():
		if request.cancel != nil {
			request.cancel()
		}
		stopCallerWatch()
		return ctx.Err()
	}
}

func (worker *speechWorker) Stop(ctx context.Context) error {
	worker.mutex.Lock()
	if !worker.started {
		worker.mutex.Unlock()
		return nil
	}
	worker.running = false
	worker.retireRemoteSpeechLocked()
	worker.confirmationID = 0
	if worker.uninterruptibleCancel != nil {
		worker.uninterruptibleCancel()
	}
	if worker.readAllCancel != nil {
		worker.readAllCancel()
		worker.readAllCancel = nil
	}
	completeSpeechRequests(worker.pending, context.Canceled)
	worker.pending = nil
	worker.noteSpeakingLocked()
	cancel := worker.cancel
	runDone := worker.runDone
	cancelDone := worker.cancelDone
	worker.mutex.Unlock()

	cancel()
	for _, done := range []chan struct{}{runDone, cancelDone} {
		select {
		case <-done:
		case <-ctx.Done():
			worker.reportOverflow()
			return fmt.Errorf("wait for speech worker: %w", ctx.Err())
		}
	}
	worker.reportOverflow()
	return nil
}

func (worker *speechWorker) run(ctx context.Context) {
	defer close(worker.runDone)
	defer func() {
		worker.mutex.Lock()
		worker.pending = nil
		worker.running = false
		worker.noteSpeakingLocked()
		worker.mutex.Unlock()
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-worker.wake:
		}
		worker.reportOverflow()

		for {
			if ctx.Err() != nil {
				return
			}
			request, ok := worker.next()
			if !ok {
				break
			}
			deliveryContext := ctx
			if request.context != nil {
				deliveryContext = request.context
			}
			err := worker.deliver(deliveryContext, request)
			completeSpeechRequest(request, err)
			worker.mutex.Lock()
			worker.uninterruptibleContext, worker.uninterruptibleCancel = nil, nil
			if request.confirmationID == worker.confirmationID {
				worker.confirmationID = 0
			}
			close(worker.activeDone)
			worker.activeDone = nil
			worker.noteSpeakingLocked()
			worker.mutex.Unlock()
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				worker.logger.Error("deliver accessible presentation", "role", request.Role, "error", err)
			}
		}
	}
}

func completeSpeechRequests(requests []speechRequest, err error) {
	for _, request := range requests {
		completeSpeechRequest(request, err)
	}
}

func completeSpeechRequest(request speechRequest, err error) {
	if request.Uninterruptible && request.cancel != nil {
		request.cancel()
	}
	if request.result == nil {
		return
	}
	select {
	case request.result <- err:
	default:
	}
}

func (worker *speechWorker) reportOverflow() {
	worker.mutex.Lock()
	if worker.overflow == worker.reported {
		worker.mutex.Unlock()
		return
	}
	dropped := worker.overflow - worker.reported
	worker.reported = worker.overflow
	total := worker.overflow
	worker.mutex.Unlock()
	worker.logger.Warn(
		"speech queue overflow",
		"dropped_requests", dropped,
		"total_dropped_requests", total,
	)
}

func (worker *speechWorker) next() (speechRequest, bool) {
	worker.mutex.Lock()
	defer worker.mutex.Unlock()
	if !worker.running || worker.interrupting || len(worker.pending) == 0 {
		return speechRequest{}, false
	}
	worker.activeDone = make(chan struct{})
	request := worker.pending[0]
	request.dequeuedAt = time.Now()
	if request.Uninterruptible {
		worker.uninterruptibleContext, worker.uninterruptibleCancel = request.context, request.cancel
	}
	request.deliveryGeneration = worker.generation
	copy(worker.pending, worker.pending[1:])
	worker.pending[len(worker.pending)-1] = speechRequest{}
	worker.pending = worker.pending[:len(worker.pending)-1]
	worker.noteSpeakingLocked()
	return request, true
}
