// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

/*
#include "commands_native.h"
#include <X11/Xlib.h>
*/
import "C"

import (
	"context"
	"errors"
	"strings"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
)

// remoteCaptureEvents bounds one capture's queued events. The reserve keeps
// room for the final release plan and end marker after an overflow.
const (
	remoteCaptureEvents  = 512
	remoteCaptureReserve = input.RemoteHeldKeyLimit*2 + 2
)

type remoteCaptureUpdate struct {
	ctx     context.Context
	session uint64 // Nonzero ends this session; zero begins capture.
	prefix  string
	result  chan remoteCaptureReply
}

type remoteCaptureReply struct {
	session uint64
	events  <-chan input.RemoteCaptureEvent
	err     error
}

// remoteCaptureOwner is confined to the command goroutine. It owns the
// exclusive grab for one capture lifetime, the repeat normalizer and the
// bypass router. Names are recorded at fresh press so a re-pressed withdrawn
// modifier carries the name it was first forwarded with.
type remoteCaptureOwner struct {
	session    uint64
	normalizer *input.RemoteRepeatNormalizer
	router     *input.RemoteCaptureRouter
	events     chan input.RemoteCaptureEvent
	names      [256]string
	ending     bool
}

// RemoteCaptureActive reports whether keys currently leave for a remote peer.
// Local key echo and interruption must stay quiet while it is set.
func (listener *CommandListener) RemoteCaptureActive() bool {
	return listener.remoteSession.Load() != 0
}

// BeginRemoteCapture takes an exclusive keyboard grab and returns the session
// and its event stream. Only the core escape (F11) and commands whose IDs start
// with localPrefix stay local: either returns the keyboard to this computer.
// Everything else is forwarded, including Cthulhu modifier chords. It waits until no key is held. It grants no consent: the
// caller must hold a live keyboard-capture lease and end capture on revocation.
func (listener *CommandListener) BeginRemoteCapture(ctx context.Context, localPrefix string) (uint64, <-chan input.RemoteCaptureEvent, error) {
	if !strings.HasPrefix(localPrefix, "tentacle/") || !strings.HasSuffix(localPrefix, "/") {
		return 0, nil, errors.New("invalid remote capture command prefix")
	}
	reply, err := listener.updateRemoteCapture(ctx, 0, localPrefix)
	return reply.session, reply.events, err
}

// EndRemoteCapture stops this session if it is still active. Owned remote keys
// are released through the event stream before it closes. It cannot end a
// newer session.
func (listener *CommandListener) EndRemoteCapture(ctx context.Context, session uint64) error {
	if session == 0 {
		return errors.New("missing remote capture session")
	}
	_, err := listener.updateRemoteCapture(ctx, session, "")
	return err
}

func (listener *CommandListener) updateRemoteCapture(ctx context.Context, session uint64, prefix string) (remoteCaptureReply, error) {
	listener.mutex.Lock()
	done := listener.done
	listener.mutex.Unlock()
	if done == nil {
		return remoteCaptureReply{}, errors.New("command listener is not running")
	}
	update := remoteCaptureUpdate{ctx: ctx, session: session, prefix: prefix, result: make(chan remoteCaptureReply, 1)}
	select {
	case listener.remoteUpdates <- update:
	case <-ctx.Done():
		return remoteCaptureReply{}, ctx.Err()
	case <-done:
		return remoteCaptureReply{}, errors.New("command listener stopped")
	}
	select {
	case reply := <-update.result:
		return reply, reply.err
	case <-done:
		return remoteCaptureReply{}, errors.New("command listener stopped")
	}
}

// syncRemoteCapture ends capture on reader policy and services begin/end
// requests between chords. The core escape never passes through here.
func (owner *commandOwner) syncRemoteCapture() {
	if owner.remote != nil && (!owner.commandGrabsAllowed() || owner.learnMode || owner.ocrReview) {
		owner.endRemoteCapture("local")
	}
	if owner.remote != nil {
		owner.flushRemote(time.Now())
	}
	if len(owner.held) != 0 {
		return
	}
	select {
	case update := <-owner.listener.remoteUpdates:
		reply := remoteCaptureReply{err: update.ctx.Err()}
		if reply.err == nil {
			if update.session != 0 {
				if owner.remote != nil && owner.remote.session == update.session {
					owner.endRemoteCapture("requested")
				}
			} else {
				reply.session, reply.events, reply.err = owner.beginRemoteCapture(update.prefix)
			}
		}
		update.result <- reply
	default:
	}
}

func (owner *commandOwner) beginRemoteCapture(prefix string) (uint64, <-chan input.RemoteCaptureEvent, error) {
	if !owner.commandGrabsAllowed() || owner.learnMode || owner.ocrReview || owner.uiSession != 0 || owner.remote != nil {
		return 0, nil, errors.New("remote capture unavailable")
	}
	local := input.CommandBindings{}
	for chord, command := range resolvedBindings(owner.layout, false, owner.overrides) {
		if strings.HasPrefix(string(command), prefix) {
			local[chord] = command
		}
	}
	router, err := input.NewRemoteCaptureRouter(input.RemoteCaptureEscape, local, owner.symbols)
	if err != nil {
		return 0, nil, err
	}
	normalizer, err := input.NewRemoteRepeatNormalizer(input.RemoteRepeatReleaseDelay)
	if err != nil {
		return 0, nil, err
	}
	if status := C.acquire_remote_keyboard(owner.device); status != 0 {
		return 0, nil, errors.New("remote keyboard capture failed")
	}
	session := owner.listener.remoteSequence.Add(1)
	owner.remote = &remoteCaptureOwner{session: session, normalizer: normalizer, router: router,
		events: make(chan input.RemoteCaptureEvent, remoteCaptureEvents)}
	owner.listener.remoteSession.Store(session)
	owner.listener.grabActive.Store(true)
	return session, owner.remote.events, nil
}

// endRemoteCapture releases every owned remote key through the event
// stream, then the end marker, and closes the stream. Physically held keys
// keep the grab until their releases arrive, so none leak to an application
// that never received the press.
func (owner *commandOwner) endRemoteCapture(reason string) {
	capture := owner.remote
	if capture == nil || capture.ending {
		return
	}
	capture.ending = true
	for _, transition := range capture.normalizer.Retire() {
		owner.routeRemote(input.RemoteCaptureKey{Keycode: transition.Keycode})
	}
	for _, transition := range capture.router.Retire().Remote {
		owner.sendRemote(input.RemoteCaptureEvent{Key: &input.RemoteCaptureTransition{Code: transition.Keycode}})
	}
	capture.events <- input.RemoteCaptureEvent{Ended: reason} // Reserved capacity.
	close(capture.events)
	owner.remote = nil
	owner.listener.remoteSession.Store(0)
	// Keys typed under the capture grab may still sit in the Xlib queue.
	// Drop them now: left queued, they would be read as a fresh local chord
	// and replayed into the focused window after the grab releases.
	owner.discardPendingRemoteKeys()
	if len(owner.held) == 0 {
		C.release_command_keyboard(owner.device)
		owner.listener.grabActive.Store(owner.learnMode || owner.uiSession != 0)
	} else {
		owner.bound = true
	}
}

// discardPendingRemoteKeys removes queued key events natively and folds them
// into held-key accounting: a discarded press whose release has not arrived
// stays held (keeping the grab until that release is swallowed), and a
// discarded release retires its press. Idempotent via endRemoteCapture's
// ending guard; it runs at most once per capture.
func (owner *commandOwner) discardPendingRemoteKeys() {
	var pending [64]C.CommandKey
	for {
		count := int(C.discard_pending_key_events(owner.device, &pending[0], C.int(len(pending))))
		if count <= 0 {
			return
		}
		for _, key := range pending[:count] {
			if key.pressed != 0 {
				owner.held[int(key.code)] = true
			} else {
				delete(owner.held, int(key.code))
			}
		}
		if count < len(pending) {
			return
		}
	}
}

// sendRemote never blocks the X thread. Running into the reserve ends
// capture; the reserve still holds the release plan and end marker.
func (owner *commandOwner) sendRemote(event input.RemoteCaptureEvent) bool {
	capture := owner.remote
	if capture == nil {
		return false
	}
	if !capture.ending && len(capture.events) >= cap(capture.events)-remoteCaptureReserve && event.Key != nil && event.Key.Pressed {
		owner.endRemoteCapture("local")
		return false
	}
	capture.events <- event
	return true
}

func (owner *commandOwner) flushRemote(now time.Time) {
	for _, transition := range owner.remote.normalizer.Flush(now) {
		owner.routeRemote(input.RemoteCaptureKey{Keycode: transition.Keycode})
	}
}

func (owner *commandOwner) handleRemoteKey(key C.CommandKey) {
	owner.bound = true
	capture := owner.remote
	event := input.Event{Keycode: uint8(key.code), Pressed: key.pressed != 0, Timestamp: uint32(key.timestamp)}
	transitions, err := capture.normalizer.Observe(event, time.Now())
	for _, transition := range transitions {
		if owner.remote == nil {
			return
		}
		routed := input.RemoteCaptureKey{Keycode: transition.Keycode, Pressed: transition.Pressed, Repeat: transition.Repeat}
		if transition.Pressed && !transition.Repeat {
			routed.Symbol = uint32(key.remoteSymbol)
			name := ""
			if native := C.XKeysymToString(C.KeySym(key.remoteSymbol)); native != nil {
				name = input.RemoteCaptureKeyName(C.GoString(native))
			}
			capture.names[transition.Keycode] = name
			routed.Unsupported = name == ""
		}
		owner.routeRemote(routed)
	}
	if err != nil && owner.remote != nil {
		owner.endRemoteCapture("local")
	}
}

func (owner *commandOwner) routeRemote(key input.RemoteCaptureKey) {
	capture := owner.remote
	if capture == nil {
		return
	}
	result, err := capture.router.Route(key)
	if err != nil {
		owner.endRemoteCapture("local") // No-op while already ending.
		return
	}
	for _, transition := range result.Remote {
		forwarded := &input.RemoteCaptureTransition{Code: transition.Keycode, Pressed: transition.Pressed, Repeat: transition.Repeat}
		if transition.Pressed && !transition.Repeat {
			forwarded.Name = capture.names[transition.Keycode]
		}
		if !owner.sendRemote(input.RemoteCaptureEvent{Key: forwarded}) {
			return
		}
	}
	if capture.ending {
		return
	}
	if result.Escape {
		owner.endRemoteCapture("escape")
		return
	}
	// A Remote shortcut returns the keyboard here instead of running: running it
	// would race with the focus change. Press it again under local focus.
	if result.Local != "" {
		owner.endRemoteCapture("requested")
	}
}
