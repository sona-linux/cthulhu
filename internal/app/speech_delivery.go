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
	"time"
	"unicode/utf8"
)

func (worker *speechWorker) deliver(ctx context.Context, request speechRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Suppressed utterances must not cancel the spoken mode announcement.
	// Mode changes already interrupt the synth through the worker barrier.
	if handled, err := worker.deliverMode(ctx, request); handled {
		return err
	}
	if handled, err := worker.deliverPhoneticHint(ctx, request); handled {
		return err
	}
	// Incoming output always queues. Only input/command handling may cancel
	// earlier speech; a delayed state or focus event is not another user action.
	if len(request.Spelling) != 0 {
		// One parent request owns its context; letter recursion must not
		// re-announce it or alter the original character's voice choice.
		if err := worker.deliverContext(ctx, request); err != nil {
			return err
		}
		request.Context = nil
		parts := request.Spelling
		voices := request.SpellingVoices
		words := request.SpellingWords
		character := request.Character
		request.Spelling = nil
		request.SpellingVoices = nil
		request.SpellingWords = nil
		request.Append = true
		for index, part := range parts {
			worker.mutex.Lock()
			interrupted := worker.generation != request.deliveryGeneration
			worker.mutex.Unlock()
			if interrupted {
				return context.Canceled
			}
			request.Text = part
			request.continuesChunk = index > 0
			request.Character = character && !(index < len(words) && words[index])
			request.VoiceType = ""
			if index < len(voices) {
				request.VoiceType = voices[index]
			}
			if err := worker.deliver(ctx, request); err != nil {
				return err
			}
		}
		return nil
	}
	if err := worker.deliverContext(ctx, request); err != nil {
		return err
	}
	if len(request.ReadAll) != 0 {
		reader, ok := worker.speaker.(interface {
			SpeakAndWait(context.Context, string, func()) error
		})
		if !ok {
			return errors.New("speech backend does not support continuous reading")
		}
		for index, part := range request.ReadAll {
			if err := ctx.Err(); err != nil {
				return err
			}
			if part.Context != nil && !request.ResetContext {
				if err := worker.deliverContextFor(ctx, request, part.Context, true); err != nil {
					return err
				}
			}
			partText := part.Text
			if len(part.Sound) != 0 && (request.soundOutput == nil || !request.soundOutput(part.Sound)) && part.FallbackText != "" {
				partText = part.FallbackText
			}
			text := worker.transformText(worker.lineText(partText, part.Line))
			delivery := request
			delivery.VoiceType, delivery.CustomEcho = part.VoiceType, part.VoiceType == "echo"
			worker.logDelivery(ctx, delivery, text, index)
			worker.observeSpeech(ctx, delivery, text, false)
			if worker.history != nil && !request.ExcludeFromHistory && request.Cause != "speech-history" {
				worker.history.add(text, request.Role)
				worker.history.spoke(text, request)
			}
			err := worker.timeSpeechBackend(ctx, delivery, true, func() error {
				if voiced, ok := worker.speaker.(interface {
					SpeakVoiceAndWait(context.Context, string, string, func()) error
				}); ok {
					return voiced.SpeakVoiceAndWait(ctx, text, part.VoiceType, part.Began)
				}
				return reader.SpeakAndWait(ctx, text, part.Began)
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
	if request.Uninterruptible {
		reader, ok := worker.speaker.(interface {
			speakUninterruptible(context.Context, string) error
		})
		if !ok {
			return errors.New("speech backend does not support uninterruptible completion")
		}
		text := worker.transformText(worker.lineText(request.Text, request.Line))
		worker.recordDelivery(ctx, request, text)
		return worker.timeSpeechBackend(ctx, request, true, func() error {
			return reader.speakUninterruptible(ctx, text)
		})
	}
	if request.Confirmation {
		text := worker.transformText(worker.lineText(request.Text, request.Line))
		worker.recordDelivery(ctx, request, text)
		if voiced, ok := worker.speaker.(interface {
			SpeakVoiceAndWait(context.Context, string, string, func()) error
		}); ok {
			return worker.timeSpeechBackend(ctx, request, true, func() error {
				return voiced.SpeakVoiceAndWait(ctx, text, "system", nil)
			})
		}
		reader, ok := worker.speaker.(interface {
			SpeakAndWait(context.Context, string, func()) error
		})
		if !ok {
			return errors.New("speech backend does not support confirmation completion")
		}
		return worker.timeSpeechBackend(ctx, request, true, func() error {
			return reader.SpeakAndWait(ctx, text, nil)
		})
	}
	if request.AwaitEnd {
		text := worker.transformText(worker.lineText(request.Text, request.Line))
		worker.recordDelivery(ctx, request, text)
		worker.observeSpeech(ctx, request, text, false)
		if voiced, ok := worker.speaker.(interface {
			SpeakVoiceAndWait(context.Context, string, string, func()) error
		}); ok {
			return worker.timeSpeechBackend(ctx, request, true, func() error {
				return voiced.SpeakVoiceAndWait(ctx, text, "system", nil)
			})
		}
		if reader, ok := worker.speaker.(interface {
			SpeakAndWait(context.Context, string, func()) error
		}); ok {
			return worker.timeSpeechBackend(ctx, request, true, func() error {
				return reader.SpeakAndWait(ctx, text, nil)
			})
		}
		// Without completion reports, speech counts only until acceptance.
		return worker.timeSpeechBackend(ctx, request, false, func() error {
			return worker.speaker.Speak(ctx, text)
		})
	}
	speak := worker.speaker.Speak
	characters := false
	waitsForEnd := false
	kind := request.VoiceType
	if kind == "" {
		switch request.Role {
		case "system":
			kind = "system"
		case "link":
			kind = "hyperlink"
		}
	}
	if voiced, ok := worker.speaker.(interface {
		SpeakVoice(context.Context, string, string) error
	}); ok {
		speak = func(ctx context.Context, text string) error { return voiced.SpeakVoice(ctx, text, kind) }
	}
	if request.Character {
		if character, ok := worker.speaker.(interface {
			SpeakCharacter(context.Context, string) error
		}); ok {
			speak = character.SpeakCharacter
			characters = true
		}
	}
	if request.CustomEcho && request.Character {
		if echo, ok := worker.speaker.(interface {
			SpeakEchoCharacter(context.Context, string) error
		}); ok {
			speak = echo.SpeakEchoCharacter
			characters = true
		}
	} else if request.CustomEcho {
		if echo, ok := worker.speaker.(interface {
			SpeakEcho(context.Context, string) error
		}); ok {
			speak = echo.SpeakEcho
		}
	}
	// A key name and its resulting caret/focus feedback arrive separately.
	// Wait for the key name's END before the next request can cancel it,
	// including when the echo voice uses a different synthesizer. New input
	// still cancels active speech through the worker's cancellation barrier.
	if request.Cause == "key-echo" {
		if voiced, ok := worker.speaker.(interface {
			SpeakVoiceAndWait(context.Context, string, string, func()) error
		}); ok {
			if request.CustomEcho {
				kind = "echo"
			}
			if request.Character && capitalCharacter(request.Text) {
				kind = capitalVoice(request.CustomEcho)
			}
			speak = func(ctx context.Context, text string) error {
				return voiced.SpeakVoiceAndWait(ctx, text, kind, nil)
			}
			characters = false // This path submits resolved text, not a CHAR command.
			waitsForEnd = true
		}
	}
	chunks := request.Chunks
	if len(chunks) == 0 {
		chunks = []string{request.Text}
	}
	for index, chunk := range chunks {
		if err := ctx.Err(); err != nil {
			return err
		}
		worker.mutex.Lock()
		interrupted := worker.generation != request.deliveryGeneration
		worker.mutex.Unlock()
		if interrupted {
			return context.Canceled
		}
		if index == 0 {
			chunk = worker.lineText(chunk, request.Line)
		}
		text := chunk
		// Character navigation and literal spelling must retain the original
		// letter and case. History rows contain the transformed delivery.
		// Spoken character names still accept pronunciation replacements.
		historyRow := request.ExcludeFromHistory && request.Role == "table cell"
		if !historyRow && !(request.Character && utf8.RuneCountInString(chunk) == 1) {
			text = worker.transformText(chunk)
		}
		if (request.Character && capitalCharacter(chunk)) || request.VoiceType == "uppercase" {
			if err := worker.presentCapital(ctx, request); err != nil {
				return err
			}
		}
		part := request
		part.Append = request.Append || index > 0
		part.continuesChunk = request.continuesChunk || index > 0
		worker.recordDelivery(ctx, part, text)
		worker.observeSpeech(ctx, part, text, characters && utf8.RuneCountInString(text) == 1 && !strings.ContainsAny(text, "\r\n\x00"))
		err := worker.timeSpeechBackend(ctx, part, waitsForEnd, func() error { return speak(ctx, text) })
		if err != nil {
			return fmt.Errorf("speak: %w", err)
		}
	}
	return nil
}

func (worker *speechWorker) recordDelivery(ctx context.Context, request speechRequest, text string) {
	worker.logDelivery(ctx, request, text, -1)
	if worker.history != nil && !request.ExcludeFromHistory && request.Cause != "speech-history" {
		worker.history.add(text, request.Role)
		worker.history.spoke(text, request)
	}
}

func (worker *speechWorker) transformText(text string) string {
	if worker.textTransform != nil {
		return worker.textTransform(text)
	}
	return text
}

// Log the text passed to the backend, including each Say All part rather than
// the entire queued batch. A delivery record is an attempt, not audible proof:
// delivery itself never cancels earlier speech, so a later "speech interrupted"
// record or a speech settings reconnection is what stops queued text.
// The generation matches the one an interruption record reports retiring.
func (worker *speechWorker) logDelivery(ctx context.Context, request speechRequest, text string, readAllIndex int) {
	if !worker.logger.Enabled(ctx, slog.LevelDebug) {
		return
	}
	if request.Role == "password text" {
		text = "[REDACTED]"
	}
	attributes := []any{"role", request.Role, "cause", request.Cause, "utterance", text,
		"generation", request.deliveryGeneration,
		"character", request.Character, "custom_echo", request.CustomEcho,
		"read_all_index", readAllIndex}
	attributes = append(attributes, worker.speechTimingAttributes(request, time.Now())...)
	worker.logger.DebugContext(ctx, "delivering accessible presentation", attributes...)
}
