// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/review"
)

type liveRegionSource interface {
	AdvanceLiveRegion(context.Context, atspi.ObjectID) (string, error)
}

func (worker *speechWorker) lastSpoken() string {
	if worker == nil || worker.history == nil {
		return ""
	}
	return worker.history.lastSpoken()
}

// Repeating and copying never replace the text they act on.
func repeatSpeech(speech speechEnqueuer, text string) {
	role := ""
	if text == "" {
		text, role = i18n.T("Nothing has been spoken yet."), "system"
	}
	speech.Enqueue(speechRequest{Text: text, Role: role, Cause: "repeat-speech", ExcludeFromHistory: true})
}

func copyLastSpeech(ctx context.Context, logger *slog.Logger, speech speechEnqueuer, text string, write func(context.Context, string) error) {
	message := i18n.T("Nothing has been spoken yet.")
	if text != "" {
		message = i18n.T("Copied last speech to clipboard.")
		deadline, cancel := context.WithTimeout(ctx, clipboardReadTimeout)
		defer cancel()
		if write == nil {
			message = i18n.T("Error accessing clipboard")
		} else if err := write(deadline, text); err != nil {
			logger.Warn("copy last speech", "error", err)
			message = i18n.T("Error accessing clipboard")
		}
	}
	if ctx.Err() == nil {
		speech.Enqueue(speechRequest{Text: message, Role: "system", Cause: "copy-last-speech", ExcludeFromHistory: true})
	}
}

func cycleLivePoliteness(ctx context.Context, logger *slog.Logger, worker *review.Worker, source liveRegionSource, speech speechEnqueuer) {
	say := func(text string) {
		speech.Enqueue(speechRequest{Text: text, Role: "system", Cause: "live-region-politeness"})
	}
	if worker == nil || source == nil {
		say(i18n.T("Not in a live region."))
		return
	}
	lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	interest, err := worker.ObjectOfInterest(lookup)
	politeness := ""
	if err == nil {
		politeness, err = source.AdvanceLiveRegion(lookup, interest.Object)
	}
	if ctx.Err() != nil {
		return
	}
	switch {
	case err != nil:
		if !errors.Is(err, atspi.ErrNotLiveRegion) {
			logger.Debug("live region unavailable", "error", err)
		}
		say(i18n.T("Not in a live region."))
	case politeness == "polite":
		say(i18n.T("Live region set to polite."))
	case politeness == "assertive":
		say(i18n.T("Live region set to assertive."))
	default:
		say(i18n.T("Live region set to off."))
	}
}

// letterChange is one background binding update. Closing done publishes
// lettersOffApplied to the preferences worker.
type letterChange struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// toggleSingleLetters changes only the native bindings. The saved shortcuts and
// the shortcut editor keep every browse key. The backend applies bindings once
// all keys are released, so neither the reply nor the next command waits.
func (worker *preferencesWorker) toggleSingleLetters() {
	if worker.live == nil || worker.bindings == nil {
		worker.announceSpeechSetting(i18n.T("Single letter navigation cannot be changed."))
		return
	}
	// Retire first: a failed change puts the flag back before done closes.
	worker.retireLetterChange()
	off := !worker.live.singleLettersOff.Load()
	worker.live.singleLettersOff.Store(off)
	if off {
		worker.announceSpeechSetting(i18n.T("Single letter navigation off"))
	} else {
		worker.announceSpeechSetting(i18n.T("Single letter navigation on"))
	}
	worker.changeLetters(worker.settings, off)
}

// changeLetters applies bindings in the background. The caller must have
// retired any earlier change; the preferences worker owns letterChange.
func (worker *preferencesWorker) changeLetters(settings config.Settings, off bool) {
	ctx, cancel := context.WithCancel(context.Background())
	change := &letterChange{cancel: cancel, done: make(chan struct{})}
	worker.letterChange = change
	go func() {
		defer close(change.done)
		defer cancel()
		err := worker.setKeyboard(ctx, settings, false, off)
		if err == nil {
			worker.lettersOffApplied = off
			return
		}
		if ctx.Err() != nil {
			return // Replaced by a newer change, or shutting down.
		}
		worker.live.singleLettersOff.Store(worker.lettersOffApplied)
		worker.logger.Warn("change single letter navigation", "error", err)
		worker.announceSpeechSetting(i18n.T("Single letter navigation cannot be changed."))
	}()
}

// retireLetterChange withdraws a change still waiting for key release, or
// waits briefly for one the backend has already begun.
func (worker *preferencesWorker) retireLetterChange() {
	if change := worker.letterChange; change != nil {
		change.cancel()
		<-change.done
		worker.letterChange = nil
	}
}
