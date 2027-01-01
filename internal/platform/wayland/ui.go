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
	nested       bool
}

func (keyboard *Keyboard) InternalUISession() uint64 { return keyboard.uiSession.Load() }
func (keyboard *Keyboard) InternalUIActive() bool    { return keyboard.uiSession.Load() != 0 }

// InternalUIEchoActive follows the applied compositor grab for a UI
// session. It remains active after the session identity is revoked until
// the session's last held key is released and the ungrab is applied.
func (keyboard *Keyboard) InternalUIEchoActive() bool { return keyboard.uiEcho.Load() }

// BeginInternalUI acknowledges exclusive capture through the shared
// interface's GrabKeyboard, even while the shortcut that asked for the form
// is still held. EndInternalUI cannot close a newer UI. There is deliberately no BeginLocalUI:
// the protocol cannot distinguish device-backed from synthesized keys,
// so local approval input stays unavailable on this backend.
func (keyboard *Keyboard) BeginInternalUI(ctx context.Context) (uint64, error) {
	return keyboard.updateInternalUi(ctx, 0, false)
}

// BeginNestedUI leaves Escape handling to the form. The compositor protocol
// cannot authorize device-only input, including for nested forms.
func (keyboard *Keyboard) BeginNestedUI(ctx context.Context, localOnly bool) (uint64, error) {
	if localOnly {
		return 0, errors.New("local approval input unavailable")
	}
	return keyboard.updateInternalUi(ctx, 0, true)
}

// EndInternalUI acknowledges as soon as the form stops receiving keys. Held
// keys keep the compositor grab until their release; InternalUIEchoActive
// reports when it ends.
func (keyboard *Keyboard) EndInternalUI(ctx context.Context, session uint64) error {
	if session == 0 {
		return errors.New("missing internal UI session")
	}
	// Revoke promptly, without waiting for the owner to take the update.
	if session > keyboard.uiSequence.Load() {
		return errors.New("unknown internal UI session")
	}
	for previous := keyboard.uiClose.Load(); previous < session; previous = keyboard.uiClose.Load() {
		if keyboard.uiClose.CompareAndSwap(previous, session) {
			break
		}
	}
	_, err := keyboard.updateInternalUi(ctx, session, false)
	return err
}

func (keyboard *Keyboard) updateInternalUi(ctx context.Context, closeSession uint64, nested bool) (uint64, error) {
	keyboard.mutex.Lock()
	done := keyboard.done
	keyboard.mutex.Unlock()
	if done == nil {
		return 0, errors.New("Wayland keyboard is not running")
	}
	update := uiUpdate{ctx: ctx, closeSession: closeSession, result: make(chan uiReply, 1), nested: nested}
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
	case <-done:
		return 0, errors.New("Wayland keyboard stopped")
	}
}

// beginInternalUi runs on the owner goroutine. The compositor grab is
// applied before the session is acknowledged, mirroring the Xorg owner.
func (owner *keyboardOwner) beginInternalUi(ctx context.Context, nested bool) (uint64, error) {
	// Without a compositor exclusive grab an internal UI could not
	// capture keys away from applications; fail like any other
	// unavailable capture (ShowActions then degrades to session zero).
	if owner.grabUnsupported || !owner.policy.enabled || owner.policy.secure || !owner.keyboard.enabled.Load() || owner.keyboard.secure.Load() || owner.learning || owner.uiSession != 0 {
		return 0, errors.New("internal UI input unavailable")
	}
	policy := owner.policy
	policy.ui = true
	if err := owner.configure(ctx, owner.configuration, policy); err != nil {
		return 0, err
	}
	owner.uiSession = owner.keyboard.uiSequence.Add(1)
	owner.uiNested = nested
	owner.uiOpening = make(map[uint16]bool, len(owner.held))
	for code := range owner.held {
		owner.uiOpening[code] = true
	}
	owner.keyboard.uiSession.Store(owner.uiSession)
	return owner.uiSession, nil
}

// dismissInternalUi only clears session identity. The owner loop's
// next policy sync releases the compositor grab, mirroring how secure
// generations retire held state outside handleKey.
func (owner *keyboardOwner) dismissInternalUi() {
	owner.uiSession = 0
	owner.uiNested = false
	owner.keyboard.uiSession.Store(0)
}

// handleUiKey consumes one key for the active session. Reader modifiers
// and their chords never become field contents. Ordinary forms dismiss on
// Escape; nested forms decide whether to close the child or the session.
func (owner *keyboardOwner) handleUiKey(key keyEvent, symbol uint32, chord input.CommandChord, timestamp uint32) error {
	if key.released {
		delete(owner.uiOpening, key.code)
		return nil
	}
	// Repeats of the shortcut that opened the form are not form input.
	if owner.uiOpening[key.code] {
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
		Text:      keyText(key, symbol),
	}
	if symbol == 0xff1b && !owner.uiNested {
		owner.dismissInternalUi()
	}
	select {
	case owner.keyboard.commands <- event:
		return nil
	default:
		return errors.New("Wayland command queue overflow")
	}
}

// keyText prefers the character reported by the shared interface and
// falls back to the keysym's Unicode mapping. Control characters never
// become field text.
func keyText(key keyEvent, symbol uint32) string {
	for _, candidate := range []uint32{key.character, symbolUtf32(key.symbol), symbolUtf32(symbol)} {
		if candidate >= 0x20 && candidate != 0x7f && candidate <= 0x10ffff {
			return string(rune(candidate))
		}
	}
	return ""
}
