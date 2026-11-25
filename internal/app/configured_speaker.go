// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"unicode"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/speech"
)

type configuredVoice interface {
	Speaker
	SpeakCharacter(context.Context, string) error
	SpeakEcho(context.Context, string) error
	SpeakAndWait(context.Context, string, func()) error
	SpeakVoice(context.Context, string, string) error
	SpeakVoiceAndWait(context.Context, string, string, func()) error
	SpeakEchoCharacter(context.Context, string) error
}

// Keep backend replacement on the preferences worker. Input cancellation can
// still reach the active backend while its replacement connects.
type configuredSpeaker struct {
	mu       sync.RWMutex
	update   sync.Mutex
	active   configuredVoice
	remote   *remoteSpeechVoice
	socket   string
	settings config.Settings
	closed   bool
	// stranded records that a hardware reopen released the old device
	// and both the candidate and the restore failed, leaving no active
	// voice. Preferences rollback uses it to retry the previous
	// configuration; ordinary failed updates keep the old voice and
	// must not be re-applied (that would cancel live speech).
	stranded bool
}

func newConfiguredSpeaker(socket string, settings config.Settings) *configuredSpeaker {
	return &configuredSpeaker{socket: socket, settings: settings}
}
func (speaker *configuredSpeaker) Connect(ctx context.Context) error {
	return speaker.UpdateConfiguration(ctx, speaker.settings)
}
func (speaker *configuredSpeaker) UpdateConfiguration(ctx context.Context, settings config.Settings) error {
	if !speaker.update.TryLock() {
		return errors.New("speech settings update already in progress")
	}
	defer speaker.update.Unlock()
	if err := config.Validate(settings); err != nil {
		return err
	}
	speaker.mu.RLock()
	current, closed := speaker.active, speaker.closed
	speaker.mu.RUnlock()
	if closed {
		return errors.New("speech is closed")
	}
	// Reuse the existing descriptor when only serial voice parameters change.
	if hardware, ok := current.(*hardwareSpeaker); ok && settings.SpeechServerFactory == "hardwarefactory" &&
		hardware.device == settings.HardwareSpeechDevice && hardware.baud == settings.HardwareSpeechBaudRate &&
		hardware.synth == settings.SpeechOutputModule {
		if err := hardware.Cancel(ctx); err != nil {
			return err
		}
		hardware.mu.Lock()
		if err := ctx.Err(); err != nil {
			hardware.mu.Unlock()
			return err
		}
		hardware.settings = settings
		hardware.mu.Unlock()
		speaker.retireRemoteVoice(settings)
		return nil
	}
	if software, ok := current.(*echoSpeaker); ok && settings.SpeechServerFactory != "hardwarefactory" {
		if err := software.UpdateConfiguration(ctx, settings); err != nil {
			return err
		}
		speaker.retireRemoteVoice(settings)
		return nil
	}
	var candidate configuredVoice
	if settings.SpeechServerFactory == "hardwarefactory" {
		candidate = &hardwareSpeaker{device: settings.HardwareSpeechDevice, baud: settings.HardwareSpeechBaudRate,
			synth: settings.SpeechOutputModule, settings: settings}
	} else {
		candidate = newEchoSpeaker(speaker.socket, settings)
	}
	if old, ok := current.(*hardwareSpeaker); ok && settings.SpeechServerFactory == "hardwarefactory" && old.sameDevice(settings) {
		return speaker.reopenHardware(ctx, old, candidate, settings)
	}
	if err := candidate.Connect(ctx); err != nil {
		return err
	}
	speaker.mu.Lock()
	if speaker.closed || ctx.Err() != nil {
		speaker.mu.Unlock()
		candidate.Close(context.Background())
		return errors.New("speech configuration was canceled")
	}
	if current != nil {
		if err := current.Cancel(ctx); err != nil {
			speaker.mu.Unlock()
			candidate.Close(context.Background())
			return err
		}
	}
	speaker.active = candidate
	speaker.stranded = false
	speaker.mu.Unlock()
	speaker.retireRemoteVoice(settings)
	// The new backend is committed. A retired connection's cleanup error must
	// not report this successful swap as a rejected preferences transaction.
	if current != nil {
		_ = current.Close(context.Background())
	}
	return nil
}

// RetuneConfiguration applies an automatic settings change, such as an
// application profile, without cancelling speech already queued. Only the
// active backend's voice parameters change; utterances queued earlier finish
// with the voice they were queued with. It returns an error, leaving speech
// untouched, when the change needs a new backend or connection set; the caller
// then decides whether UpdateConfiguration, which cancels, is acceptable.
func (speaker *configuredSpeaker) RetuneConfiguration(ctx context.Context, settings config.Settings) error {
	if !speaker.update.TryLock() {
		return errors.New("speech settings update already in progress")
	}
	defer speaker.update.Unlock()
	if err := config.Validate(settings); err != nil {
		return err
	}
	speaker.mu.RLock()
	current, closed := speaker.active, speaker.closed
	speaker.mu.RUnlock()
	if closed {
		return errors.New("speech is closed")
	}
	switch voice := current.(type) {
	case *hardwareSpeaker:
		// Serial voice parameters are sent with each utterance.
		if settings.SpeechServerFactory != "hardwarefactory" || voice.device != settings.HardwareSpeechDevice ||
			voice.baud != settings.HardwareSpeechBaudRate || voice.synth != settings.SpeechOutputModule {
			return speech.ErrRetuneNeedsReconnect
		}
		voice.mu.Lock()
		voice.settings = settings
		voice.mu.Unlock()
	case *echoSpeaker:
		if settings.SpeechServerFactory == "hardwarefactory" {
			return speech.ErrRetuneNeedsReconnect
		}
		if err := voice.RetuneConfiguration(ctx, settings); err != nil {
			return err
		}
	default:
		return speech.ErrRetuneNeedsReconnect
	}
	speaker.retireRemoteVoice(settings)
	return nil
}

// reopenHardware moves a hardware device to new settings (synthesizer or baud
// rate). The transport locks the device, so the current owner is released
// before the new one opens; if the new settings cannot open it, the previous
// configuration is reopened so speech keeps working.
func (speaker *configuredSpeaker) reopenHardware(ctx context.Context, old *hardwareSpeaker, candidate configuredVoice, settings config.Settings) error {
	speaker.mu.Lock()
	if speaker.closed || ctx.Err() != nil {
		speaker.mu.Unlock()
		return errors.New("speech configuration was canceled")
	}
	speaker.active = nil
	speaker.mu.Unlock()
	_ = old.Close(context.Background()) // Being replaced; Close cancels speech first.
	connectErr := candidate.Connect(ctx)
	if connectErr == nil {
		connectErr = ctx.Err()
		if connectErr != nil {
			// Release a connected candidate before restoring the exclusive
			// device lock. A failed Connect has no live client to close.
			_ = candidate.Close(context.Background())
		}
	}
	next := candidate
	if connectErr != nil {
		old.mu.RLock()
		next = &hardwareSpeaker{device: old.device, baud: old.baud, synth: old.synth, settings: old.settings}
		old.mu.RUnlock()
		if err := next.Connect(context.Background()); err != nil {
			speaker.mu.Lock()
			speaker.stranded = true
			speaker.mu.Unlock()
			return errors.Join(connectErr, err)
		}
	}
	speaker.mu.Lock()
	if speaker.closed {
		speaker.mu.Unlock()
		_ = next.Close(context.Background())
		return errors.New("speech configuration was canceled")
	}
	speaker.active = next
	speaker.stranded = false
	speaker.mu.Unlock()
	if connectErr != nil {
		return connectErr
	}
	speaker.retireRemoteVoice(settings)
	return nil
}

// speechStranded reports whether the last hardware reopen left no
// active voice (see the stranded field). Preferences rollback retries
// the previous configuration only in that case.
func (speaker *configuredSpeaker) speechStranded() bool {
	speaker.mu.RLock()
	defer speaker.mu.RUnlock()
	return speaker.stranded && !speaker.closed
}

func (speaker *configuredSpeaker) voice() (configuredVoice, error) {
	speaker.mu.RLock()
	defer speaker.mu.RUnlock()
	if speaker.active == nil || speaker.closed {
		return nil, errors.New("speech is not connected")
	}
	return speaker.active, nil
}
func (speaker *configuredSpeaker) Speak(ctx context.Context, text string) error {
	voice, err := speaker.voice()
	if err != nil {
		return err
	}
	return voice.Speak(ctx, text)
}
func (speaker *configuredSpeaker) SpeakEcho(ctx context.Context, text string) error {
	voice, err := speaker.voice()
	if err != nil {
		return err
	}
	return voice.SpeakEcho(ctx, text)
}
func (speaker *configuredSpeaker) SpeakVoice(ctx context.Context, text, kind string) error {
	voice, err := speaker.voice()
	if err != nil {
		return err
	}
	return voice.SpeakVoice(ctx, text, kind)
}
func (speaker *configuredSpeaker) SpeakVoiceAndWait(ctx context.Context, text, kind string, began func()) error {
	voice, err := speaker.voice()
	if err != nil {
		return err
	}
	return voice.SpeakVoiceAndWait(ctx, text, kind, began)
}
func (speaker *configuredSpeaker) SpeakEchoCharacter(ctx context.Context, text string) error {
	voice, err := speaker.voice()
	if err != nil {
		return err
	}
	return voice.SpeakEchoCharacter(ctx, text)
}
func (speaker *configuredSpeaker) SpeakCharacter(ctx context.Context, text string) error {
	voice, err := speaker.voice()
	if err != nil {
		return err
	}
	return voice.SpeakCharacter(ctx, text)
}
func (speaker *configuredSpeaker) SpeakAndWait(ctx context.Context, text string, began func()) error {
	voice, err := speaker.voice()
	if err != nil {
		return err
	}
	return voice.SpeakAndWait(ctx, text, began)
}

func (speaker *configuredSpeaker) speakUninterruptible(ctx context.Context, text string) error {
	voice, err := speaker.voice()
	if err != nil {
		return err
	}
	reader, ok := voice.(interface {
		speakUninterruptible(context.Context, string) error
	})
	if !ok {
		return errors.New("speech backend does not report utterance completion")
	}
	return reader.speakUninterruptible(ctx, text)
}
func (speaker *configuredSpeaker) Cancel(ctx context.Context) error {
	speaker.mu.RLock()
	voice := speaker.active
	remote := speaker.remote
	speaker.mu.RUnlock()
	var result error
	if voice != nil {
		result = voice.Cancel(ctx)
	}
	if remote != nil {
		result = errors.Join(result, remote.Cancel(ctx))
	}
	return result
}
func (speaker *configuredSpeaker) Close(ctx context.Context) error {
	speaker.update.Lock()
	defer speaker.update.Unlock()
	speaker.mu.Lock()
	voice := speaker.active
	remote := speaker.remote
	speaker.active, speaker.closed = nil, true
	speaker.remote = nil
	speaker.mu.Unlock()
	var result error
	if remote != nil {
		result = remote.Close(ctx)
	}
	if voice == nil {
		return result
	}
	return errors.Join(result, voice.Close(ctx))
}

type hardwareSpeaker struct {
	mu            sync.RWMutex
	device, synth string
	baud          int
	client        *speech.Hardware
	settings      config.Settings
}

func (speaker *hardwareSpeaker) Connect(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	client, err := speech.NewHardware(speaker.device, speaker.synth, speaker.baud)
	if err != nil {
		return err
	}
	speaker.client = client
	return nil
}
func (speaker *hardwareSpeaker) Speak(ctx context.Context, text string) error {
	return speaker.speak(ctx, text, false, "default")
}
func (speaker *hardwareSpeaker) SpeakEcho(ctx context.Context, text string) error {
	return speaker.speak(ctx, text, true, "default")
}
func (speaker *hardwareSpeaker) SpeakCharacter(ctx context.Context, text string) error {
	return speaker.speakCharacter(ctx, text, false)
}
func (speaker *hardwareSpeaker) SpeakEchoCharacter(ctx context.Context, text string) error {
	return speaker.speakCharacter(ctx, text, true)
}
func (speaker *hardwareSpeaker) speakCharacter(ctx context.Context, text string, echo bool) error {
	r, size := utf8.DecodeRuneInString(text)
	kind := "default"
	if size == len(text) && unicode.IsUpper(r) {
		kind = "uppercase"
	}
	return speaker.speak(ctx, text, echo, kind)
}
func (speaker *hardwareSpeaker) SpeakVoice(ctx context.Context, text, kind string) error {
	if kind == "echo" {
		return speaker.SpeakEcho(ctx, text)
	}
	if kind == "uppercase-echo" {
		return speaker.speak(ctx, text, true, "uppercase")
	}
	return speaker.speak(ctx, text, false, kind)
}

// Unset hardware voice fields fall back to the old-scale mids (rate 50 of
// 0..99, pitch/volume 5 of 0..9) converted with the hardware legacy
// formula config migration uses, hardware.LegacyValue: rate
// round(200*50/99-100) = 1, pitch/volume round(200*5/9-100) = 11 on the
// -100..100 scale hardware.Parameters expects.
const (
	hardwareDefaultRate   = 1.0
	hardwareDefaultPitch  = 11.0
	hardwareDefaultVolume = 11.0
)

func hardwareVoiceFor(settings config.Settings, echo bool, kind string) speech.HardwareVoice {
	voice := config.EffectiveVoice(settings, "default")
	if echo && settings.UseCustomEchoVoice {
		if value := settings.EchoVoice.Rate; value != nil {
			voice.Rate = value
		}
		if value := settings.EchoVoice.AveragePitch; value != nil {
			voice.AveragePitch = value
		}
		if value := settings.EchoVoice.Gain; value != nil {
			voice.Gain = value
		}
	}
	settings.DefaultVoice = voice
	voice = config.EffectiveVoice(settings, kind)
	// Hardware has a single serial engine; echo uses that same synth with its
	// custom numeric voice settings. Restore the default values each utterance.
	if voice.Rate == nil {
		value := hardwareDefaultRate
		voice.Rate = &value
	}
	if voice.AveragePitch == nil {
		value := hardwareDefaultPitch
		voice.AveragePitch = &value
	}
	if voice.Gain == nil {
		value := hardwareDefaultVolume
		voice.Gain = &value
	}
	return speech.HardwareVoice{Rate: voice.Rate, Pitch: voice.AveragePitch, Volume: voice.Gain}
}

func (speaker *hardwareSpeaker) speak(ctx context.Context, text string, echo bool, kind string) error {
	speaker.mu.RLock()
	defer speaker.mu.RUnlock()
	return speaker.client.Speak(ctx, text, hardwareVoiceFor(speaker.settings, echo, kind))
}
func (speaker *hardwareSpeaker) SpeakAndWait(ctx context.Context, text string, began func()) error {
	return speaker.SpeakVoiceAndWait(ctx, text, "default", began)
}
func (speaker *hardwareSpeaker) SpeakVoiceAndWait(ctx context.Context, text, kind string, began func()) error {
	// These protocols provide no utterance-completion event. Match Python's
	// queued Say All behavior; progress denotes transmission, not audible end.
	if err := speaker.SpeakVoice(ctx, text, kind); err != nil {
		return err
	}
	if began != nil {
		began()
	}
	return nil
}

// sameDevice reports whether settings name the device this speaker holds:
// both DECtalk USB, or the same serial path.
func (speaker *hardwareSpeaker) sameDevice(settings config.Settings) bool {
	usb := speaker.synth == "dectalk-usb"
	if usb || settings.SpeechOutputModule == "dectalk-usb" {
		return usb && settings.SpeechOutputModule == "dectalk-usb"
	}
	return filepath.Clean(speaker.device) == filepath.Clean(settings.HardwareSpeechDevice)
}

func (speaker *hardwareSpeaker) Cancel(ctx context.Context) error { return speaker.client.Cancel(ctx) }
func (speaker *hardwareSpeaker) Close(ctx context.Context) error  { return speaker.client.Close(ctx) }
