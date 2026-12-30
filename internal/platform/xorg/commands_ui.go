// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

/*
#cgo pkg-config: xkbcommon
#cgo pkg-config: xi
#include "commands_native.h"
*/
import "C"

import (
	"context"
	"errors"
	"fmt"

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
	localOnly    bool
	nested       bool
}

func (listener *CommandListener) InternalUISession() uint64  { return listener.uiSession.Load() }
func (listener *CommandListener) InternalUIActive() bool     { return listener.uiSession.Load() != 0 }
func (listener *CommandListener) InternalUIEchoActive() bool { return listener.uiEcho.Load() }

// BeginInternalUI acknowledges exclusive capture without changing X input
// focus. It does not wait for the shortcut that asked for the form to be
// released. EndInternalUI cannot close a newer UI.
func (listener *CommandListener) BeginInternalUI(ctx context.Context) (uint64, error) {
	return listener.updateInternalUi(ctx, 0, false, false)
}

// BeginLocalUI admits only device-backed XI2 events and excludes XTEST. This
// is a core API, never a Tentacle-controlled form flag. It fails on unsupported
// servers; ordinary forms keep their existing input path.
func (listener *CommandListener) BeginLocalUI(ctx context.Context) (uint64, error) {
	return listener.updateInternalUi(ctx, 0, true, false)
}

// BeginNestedUI keeps Escape in the captured session until its form handles
// it. A local-only form still uses device-backed authorization.
func (listener *CommandListener) BeginNestedUI(ctx context.Context, localOnly bool) (uint64, error) {
	return listener.updateInternalUi(ctx, 0, localOnly, true)
}

// EndInternalUI acknowledges as soon as the form stops receiving keys. A chord
// still held stays captured until its release; InternalUIEchoActive reports
// when the keyboard is back with the application.
func (listener *CommandListener) EndInternalUI(ctx context.Context, session uint64) error {
	if session == 0 {
		return errors.New("missing internal UI session")
	}
	// Revoke promptly, without waiting for the owner to take the update.
	if session > listener.uiSequence.Load() {
		return errors.New("unknown internal UI session")
	}
	for previous := listener.uiClose.Load(); previous < session; previous = listener.uiClose.Load() {
		if listener.uiClose.CompareAndSwap(previous, session) {
			break
		}
	}
	_, err := listener.updateInternalUi(ctx, session, false, false)
	return err
}
func (listener *CommandListener) updateInternalUi(ctx context.Context, closeSession uint64, localOnly, nested bool) (uint64, error) {
	listener.mutex.Lock()
	done := listener.done
	listener.mutex.Unlock()
	if done == nil {
		return 0, errors.New("command listener is not running")
	}
	update := uiUpdate{ctx: ctx, closeSession: closeSession, result: make(chan uiReply, 1), localOnly: localOnly, nested: nested}
	select {
	case listener.uiUpdates <- update:
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-done:
		return 0, errors.New("command listener stopped")
	}
	select {
	case result := <-update.result:
		return result.session, result.err
	case <-done:
		return 0, errors.New("command listener stopped")
	}
}

func (owner *commandOwner) beginInternalUiMode(localOnly, nested bool) (uint64, error) {
	if !owner.commandGrabsAllowed() || owner.learnMode || owner.ocrReview || owner.uiSession != 0 || owner.remote != nil {
		return 0, errors.New("internal UI input unavailable")
	}
	var revert C.int
	C.XGetInputFocus(owner.device.display, &owner.uiFocus, &revert)
	if owner.uiFocus == 0 || owner.uiFocus == 1 {
		return 0, errors.New("no focused application")
	}
	owner.uiWindow = C.read_foreground(owner.device.display).window
	var status C.int
	if localOnly {
		status = C.acquire_local_keyboard(owner.device)
	} else {
		status = C.acquire_internal_keyboard(owner.device)
	}
	if status != 0 {
		return 0, fmt.Errorf("internal keyboard capture failed: %d", int(status))
	}
	owner.uiSession = owner.listener.uiSequence.Add(1)
	owner.uiNested = nested
	owner.uiOpening = make(map[int]bool, len(owner.held))
	for code := range owner.held {
		owner.uiOpening[code] = true
	}
	owner.listener.uiSession.Store(owner.uiSession)
	owner.listener.uiEcho.Store(true)
	owner.listener.grabActive.Store(true)
	return owner.uiSession, nil
}

func (owner *commandOwner) beginInternalUi() (uint64, error) {
	return owner.beginInternalUiMode(false, false)
}

func (owner *commandOwner) dismissInternalUi() {
	owner.uiSession = 0
	owner.uiNested = false
	owner.listener.uiSession.Store(0)
	C.reset_internal_compose(owner.device)
	if len(owner.held) == 0 {
		C.release_command_keyboard(owner.device)
		owner.listener.uiEcho.Store(false)
		owner.listener.grabActive.Store(false)
	}
}
func (owner *commandOwner) reportUiFailure(err error) bool {
	owner.listener.failures <- err
	return false
}
func (owner *commandOwner) syncInternalUi() bool {
	if owner.uiSession != 0 {
		var focus C.Window
		var revert C.int
		C.XGetInputFocus(owner.device.display, &focus, &revert)
		requestedClose := owner.listener.uiClose.Load() == owner.uiSession
		if requestedClose || !owner.commandGrabsAllowed() || focus != owner.uiFocus || C.read_foreground(owner.device.display).window != owner.uiWindow {
			session := owner.uiSession
			owner.dismissInternalUi()
			// Retain ownership of the current chord until its releases arrive.
			owner.bound = len(owner.held) != 0
			if !requestedClose && !owner.listener.enqueueSecureCommand(input.CommandEvent{Command: input.InternalUIDismiss, UISession: session}) {
				return owner.reportUiFailure(errors.New("internal UI queue overflow"))
			}
		}
	}
	if owner.uiPending == nil {
		select {
		case update := <-owner.listener.uiUpdates:
			owner.uiPending = &update
		default:
			return true
		}
	}
	update := *owner.uiPending
	result := uiReply{err: update.ctx.Err()}
	switch {
	case result.err != nil:
	case update.closeSession != 0:
		if update.closeSession == owner.uiSession {
			owner.dismissInternalUi()
			owner.bound = len(owner.held) != 0
		}
	case !owner.canBeginUi(update.localOnly):
		return true // Retry after the held keys change.
	default:
		result.session, result.err = owner.beginInternalUiMode(update.localOnly, update.nested)
	}
	owner.uiPending = nil
	update.result <- result
	return true
}

// canBeginUi admits a form while the reader still owns the shortcut that asked
// for it, since those releases never reach an application. An unfinished or
// replayed chord belongs to the application, and a local-only form must not
// inherit any held key.
func (owner *commandOwner) canBeginUi(localOnly bool) bool {
	return len(owner.held) == 0 || !localOnly && owner.bound && !owner.passThrough
}

func (owner *commandOwner) handleInternalKey(key C.CommandKey, repeated bool) bool {
	owner.bound = true
	owner.router.Handle(uint32(key.symbol), uint16(key.code), uint16(key.modifiers), key.pressed != 0)
	if key.pressed == 0 {
		delete(owner.uiOpening, int(key.code))
		return true
	}
	// Repeats of the shortcut that opened the form are not form input.
	if owner.uiOpening[int(key.code)] {
		return true
	}
	symbol := uint32(key.symbol)
	if key.textSymbol != 0 {
		symbol = uint32(key.textSymbol)
	}
	chord := owner.router.Chord(symbol, uint16(key.modifiers))
	// Reader modifiers and their initiating chord never become field contents.
	if owner.router.IsModifier(uint32(key.symbol)) {
		return true
	}
	if chord.CthulhuModifier && uint32(key.symbol) != 0xff1b {
		return true
	}
	if key.symbol == 0xff1b && repeated {
		return true
	}
	event := input.CommandEvent{Command: input.InternalUIKey, UISession: owner.uiSession, Timestamp: uint32(key.timestamp), Chord: chord, Text: C.GoString(&key.text[0])}
	if uint32(key.symbol) == 0xff1b && !owner.uiNested {
		owner.dismissInternalUi()
	}
	if !owner.listener.enqueueSecureCommand(event) {
		return owner.reportUiFailure(errors.New("internal UI queue overflow"))
	}
	return true
}
