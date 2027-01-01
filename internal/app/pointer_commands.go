// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"errors"
	"image"
	"log/slog"
	"strings"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/lifecycle"
	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
	"git.stormux.org/storm/cthulhu/internal/presentation"
	"git.stormux.org/storm/cthulhu/internal/review"
	"git.stormux.org/storm/cthulhu/internal/wine"
)

const (
	pointerLookupTimeout = 2 * time.Second
	// Held shortcut keys keep a keyboard grab. It stops menus from opening and
	// makes toolkits report their window as inactive, without usable bounds.
	pointerReleaseTimeout = 3 * time.Second
	// The application learns of the release a moment after Cthulhu does.
	pointerReactivationTimeout = 300 * time.Millisecond
	pointerInputTimeout        = 50 * time.Millisecond
)

type pointerClicker interface {
	ClickItem(ctx context.Context, foreground, target uint64, point image.Point, button int) error
	ClickPointer(ctx context.Context, point image.Point, button int) error
}

type pointerTargetSource interface {
	CapturePointerTarget(context.Context, atspi.ObjectID, *atspi.Rectangle, int) (atspi.PointerTarget, error)
}

type pointerInterestSource interface {
	QueueInterest(context.Context) func() (review.Interest, error)
}

type pointerRequest struct {
	event       input.CommandEvent
	resolve     func() (review.Interest, error)
	cancel      context.CancelFunc
	followMouse bool
}

// pointerCommands performs mouse clicks away from the command loop, in order,
// so two quick presses reach the application as a double click.
type pointerCommands struct {
	logger       *slog.Logger
	clicker      pointerClicker // nil when the display server offers no clicks
	targets      pointerTargetSource
	interest     pointerInterestSource
	actions      accessibleActionSource
	wine         *wine.ReviewRegistry
	grab         commandGrabState
	gate         *focusGate
	intent       *pointerIntent
	say          func(string)
	requests     chan pointerRequest
	mouseEnabled func() bool
	cancel       context.CancelFunc
	done         chan struct{}
}

func newPointerCommands(logger *slog.Logger, commands commandListener, adapter Adapter, interest pointerInterestSource, gate *focusGate, intent *pointerIntent, say func(string)) *pointerCommands {
	pointer := &pointerCommands{logger: logger, interest: interest, gate: gate, intent: intent, say: say,
		requests: make(chan pointerRequest, 4)}
	pointer.clicker, _ = commands.(pointerClicker)
	pointer.grab, _ = commands.(commandGrabState)
	pointer.targets, _ = adapter.(pointerTargetSource)
	pointer.actions, _ = adapter.(accessibleActionSource)
	return pointer
}

func (pointer *pointerCommands) service() lifecycle.Service {
	return lifecycle.Service{Name: "pointer commands", Start: func(ctx context.Context) error {
		ctx, pointer.cancel = context.WithCancel(ctx)
		pointer.done = make(chan struct{})
		go func() {
			defer close(pointer.done)
			for {
				select {
				case <-ctx.Done():
					return
				case request := <-pointer.requests:
					pointer.perform(ctx, request)
				}
			}
		}()
		return nil
	}, Stop: func(ctx context.Context) error {
		if pointer.cancel == nil {
			return nil
		}
		pointer.cancel()
		select {
		case <-pointer.done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
}

// Handle queues a pointer command and reports whether the event was one.
func (pointer *pointerCommands) Handle(ctx context.Context, event input.CommandEvent) bool {
	switch event.Command {
	case input.PointerLeftClick, input.PointerRightClick, input.PointerMoveToItem:
	default:
		return false
	}
	if pointer == nil {
		return true
	}
	if pointer.blocked() {
		return true
	}
	request := pointerRequest{event: event}
	request.followMouse = event.Command != input.PointerMoveToItem && pointer.clicker != nil &&
		event.PointerKnown && pointer.mouseEnabled != nil && pointer.mouseEnabled()
	if request.followMouse {
		pointer.intent.expect(event)
	}
	lookup, cancel := context.WithTimeout(ctx, pointerLookupTimeout)
	request.resolve, request.cancel = pointer.interest.QueueInterest(lookup), cancel
	select {
	case pointer.requests <- request:
	default:
		cancel()
		pointer.logger.Debug("pointer command dropped", "command", event.Command)
	}
	return true
}

func (pointer *pointerCommands) blocked() bool {
	return pointer.gate != nil && (pointer.gate.Locked() || pointer.gate.Suspended())
}

func (pointer *pointerCommands) perform(ctx context.Context, request pointerRequest) {
	defer request.cancel()
	if pointer.blocked() {
		return
	}
	command := request.event.Command
	button := map[input.Command]int{input.PointerLeftClick: 1, input.PointerRightClick: 3}[command]
	if pointer.clicker == nil && button != 1 {
		pointer.say(i18n.T("Mouse control is not available in this session."))
		return
	}
	name, atMouse, ready := pointer.mouseTarget(ctx, request)
	if !ready {
		return
	}
	var interest review.Interest
	if !atMouse {
		var err error
		interest, err = request.resolve()
		if err != nil {
			pointer.logger.Debug("pointer item unavailable", "error", err)
			pointer.say(i18n.T("No item to use the mouse on."))
			return
		}
	}
	if !pointer.waitForRelease(ctx) {
		if ctx.Err() == nil {
			pointer.say(i18n.T("Cancelled because a key was held down."))
		}
		return
	}
	if ctx.Err() != nil || pointer.blocked() {
		return
	}
	var err error
	if atMouse {
		err = pointer.clicker.ClickPointer(ctx, request.event.Pointer, button)
	} else {
		name, err = pointer.useItem(ctx, interest, button)
	}
	switch {
	case err == nil:
		pointer.say(pointerResult(button, name))
	case ctx.Err() != nil:
	case errors.Is(err, xorg.ErrPointerUncertain):
		// The application may have seen the click; never activate it twice.
		pointer.say(i18n.T("The click may not have finished."))
	case button == 1 && !atMouse && pointer.actions != nil && !reservedWineID(interest.Object):
		pointer.logger.Debug("pointer click unavailable, using the default action", "error", err)
		if performDefaultAction(ctx, pointer.logger, interest.Object, pointer.actions, pointer.say, pointer.gate) {
			pointer.say(i18n.T("Activated without the mouse."))
		}
	default:
		pointer.logger.Debug("pointer command unavailable", "command", command, "error", err)
		pointer.say(i18n.T("The mouse cannot reach this item."))
	}
}

func (pointer *pointerCommands) mouseTarget(ctx context.Context, request pointerRequest) (string, bool, bool) {
	if !request.followMouse {
		return "", false, true
	}
	deadline := time.NewTimer(pointerInputTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(2 * time.Millisecond)
	defer ticker.Stop()
	for {
		name, mouse, err := pointer.intent.target(request.event)
		if err == nil {
			return name, mouse, true
		}
		if !errors.Is(err, errPointerInputPending) {
			pointer.say(i18n.T("The mouse cannot reach this item."))
			return "", false, false
		}
		select {
		case <-ctx.Done():
			return "", false, false
		case <-deadline.C:
			pointer.say(i18n.T("The mouse cannot reach this item."))
			return "", false, false
		case <-ticker.C:
		}
	}
}

func (pointer *pointerCommands) useItem(ctx context.Context, interest review.Interest, button int) (string, error) {
	if pointer.clicker == nil {
		return "", xorg.ErrPointerUnavailable
	}
	offset := interest.Offset
	var zone *atspi.Rectangle
	if interest.HasZone {
		zone = &interest.Zone
	}
	if interest.HasCharacter {
		offset = interest.Character
	}
	lookup, cancel := context.WithTimeout(ctx, pointerLookupTimeout)
	defer cancel()
	var target atspi.PointerTarget
	var err error
	if reservedWineID(interest.Object) {
		target, err = captureWinePointerTarget(lookup, pointer.wine, interest)
	} else if pointer.targets != nil {
		target, err = pointer.targets.CapturePointerTarget(lookup, interest.Object, zone, offset)
		for started := time.Now(); errors.Is(err, atspi.ErrOCRGeometry) && time.Since(started) < pointerReactivationTimeout; {
			select {
			case <-lookup.Done():
				return "", lookup.Err()
			case <-time.After(20 * time.Millisecond):
			}
			target, err = pointer.targets.CapturePointerTarget(lookup, interest.Object, zone, offset)
		}
	} else {
		err = xorg.ErrPointerUnavailable
	}
	if err != nil {
		return "", err
	}
	bounds := target.ScreenBounds
	if bounds.Empty() {
		return "", xorg.ErrPointerUnavailable
	}
	point := image.Pt(bounds.Min.X+(bounds.Dx()-1)/2, bounds.Min.Y+(bounds.Dy()-1)/2)
	// Record this first: mouse review polls and must not read our own move.
	pointer.intent.route(point)
	err = pointer.clicker.ClickItem(ctx, target.Foreground.Client.Window, target.Window, point, button)
	return pointerItemName(target.Name, target.Role), err
}

func (pointer *pointerCommands) waitForRelease(ctx context.Context) bool {
	return pointer.grab == nil || waitForRelease(ctx, pointer.grab.CommandGrabActive)
}

func waitForRelease(ctx context.Context, held func() bool) bool {
	if !held() {
		return true
	}
	deadline := time.NewTimer(pointerReleaseTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-deadline.C:
			return false
		case <-ticker.C:
			if !held() {
				return true
			}
		}
	}
}

func pointerItemName(name, role string) string {
	return strings.TrimSpace(strings.TrimSpace(name) + " " + presentation.SpokenRole(role))
}

func pointerResult(button int, name string) string {
	switch {
	case button == 1 && name == "":
		return i18n.T("Clicked")
	case button == 1:
		return i18n.Format("Clicked {0}", name)
	case button == 3 && name == "":
		return i18n.T("Right clicked")
	case button == 3:
		return i18n.Format("Right clicked {0}", name)
	case name == "":
		return i18n.T("Mouse moved")
	}
	return i18n.Format("Mouse moved to {0}", name)
}
