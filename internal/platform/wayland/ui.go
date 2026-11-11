// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package wayland

import (
	"context"
	"errors"

	"git.stormux.org/storm/cthulhu/internal/input"
)

type uiReply struct {
	session uint64
	err     error
}

type uiUpdate struct {
	ctx          context.Context
	closeSession uint64
	result       chan uiReply
}

func (keyboard *Keyboard) InternalUISession() uint64 { return keyboard.uiSession.Load() }
func (keyboard *Keyboard) InternalUIActive() bool    { return keyboard.uiSession.Load() != 0 }

// InternalUIEchoActive follows the session itself; the owner retains the
// compositor grab until the session's last held key is released and the
// ungrab is applied, so echo suppression never outlives key capture by
// more than one policy cycle.
func (keyboard *Keyboard) InternalUIEchoActive() bool { return keyboard.uiSession.Load() != 0 }

// BeginInternalUI acknowledges exclusive capture through the shared
// interface's GrabKeyboard. EndInternalUI waits for physical releases,
// and cannot close a newer UI. There is deliberately no BeginLocalUI:
// the protocol cannot distinguish device-backed from synthesized keys,
// so local approval input stays unavailable on this backend.
func (keyboard *Keyboard) BeginInternalUI(ctx context.Context) (uint64, error) {
	return keyboard.update_internal_ui(ctx, 0)
}

func (keyboard *Keyboard) EndInternalUI(ctx context.Context, session uint64) error {
	if session == 0 {
		return errors.New("missing internal UI session")
	}
	// Revoke promptly even when the acknowledgement must wait for a held key.
	if session > keyboard.uiSequence.Load() {
		return errors.New("unknown internal UI session")
	}
	for previous := keyboard.uiClose.Load(); previous < session; previous = keyboard.uiClose.Load() {
		if keyboard.uiClose.CompareAndSwap(previous, session) {
			break
		}
	}
	_, err := keyboard.update_internal_ui(ctx, session)
	return err
}

func (keyboard *Keyboard) update_internal_ui(ctx context.Context, closeSession uint64) (uint64, error) {
	keyboard.mutex.Lock()
	done := keyboard.done
	keyboard.mutex.Unlock()
	if done == nil {
		return 0, errors.New("Wayland keyboard is not running")
	}
	update := uiUpdate{ctx: ctx, closeSession: closeSession, result: make(chan uiReply, 1)}
	select {
	case keyboard.uiUpdates <- update:
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-done:
		return 0, errors.New("Wayland keyboard stopped")
	}
	select {
	case result := <-update.result:
		return result.session, result.err
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-done:
		return 0, errors.New("Wayland keyboard stopped")
	}
}

// begin_internal_ui runs on the owner goroutine. The compositor grab is
// applied before the session is acknowledged, mirroring the Xorg owner.
func (owner *keyboardOwner) begin_internal_ui(ctx context.Context) (uint64, error) {
	if !owner.policy.enabled || owner.policy.secure || owner.learning || owner.uiSession != 0 {
		return 0, errors.New("internal UI input unavailable")
	}
	policy := owner.policy
	policy.ui = true
	if err := owner.configure(ctx, owner.configuration, policy); err != nil {
		return 0, err
	}
	owner.uiSession = owner.keyboard.uiSequence.Add(1)
	owner.keyboard.uiSession.Store(owner.uiSession)
	return owner.uiSession, nil
}

// dismiss_internal_ui only clears session identity. The owner loop's
// next policy sync releases the compositor grab, mirroring how secure
// generations retire held state outside handle_key.
func (owner *keyboardOwner) dismiss_internal_ui() {
	owner.uiSession = 0
	owner.keyboard.uiSession.Store(0)
}

// handle_ui_key consumes one key for the active session. Reader modifiers
// and their chords never become field contents; Escape reports the key
// and dismisses the session, matching the Xorg owner.
func (owner *keyboardOwner) handle_ui_key(key keyEvent, symbol uint32, chord input.CommandChord, repeated bool, timestamp uint32) error {
	if key.released || repeated {
		return nil
	}
	if owner.router.IsModifier(key.symbol) {
		return nil
	}
	if chord.CthulhuModifier && symbol != 0xff1b {
		return nil
	}
	event := input.CommandEvent{
		Command:   input.InternalUIKey,
		UISession: owner.uiSession,
		Timestamp: timestamp,
		Chord:     chord,
		Text:      key_text(key, symbol),
	}
	if symbol == 0xff1b {
		owner.dismiss_internal_ui()
	}
	select {
	case owner.keyboard.commands <- event:
		return nil
	default:
		return errors.New("Wayland command queue overflow")
	}
}

// key_text prefers the character reported by the shared interface and
// falls back to the keysym's Unicode mapping. Control characters never
// become field text.
func key_text(key keyEvent, symbol uint32) string {
	for _, candidate := range []uint32{key.character, symbol_utf32(symbol), symbol_utf32(key.symbol)} {
		if candidate >= 0x20 && candidate != 0x7f && candidate <= 0x10ffff {
			return string(rune(candidate))
		}
	}
	return ""
}
