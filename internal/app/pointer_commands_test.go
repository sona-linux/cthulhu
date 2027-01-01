// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"errors"
	"image"
	"io"
	"log/slog"
	"reflect"
	"sync/atomic"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/platform/xorg"
	"git.stormux.org/storm/cthulhu/internal/review"
)

type pointerFake struct {
	interest    review.Interest
	interestErr error
	resolved    []atspi.ObjectID
	target      atspi.PointerTarget
	targetErr   error
	offset      int
	inactive    int // lookups that fail before the window is active again
	zone        *atspi.Rectangle
	clickErr    error
	clicks      []pointerFakeClick
	actions     []string
	performed   []string
	said        []string
	held        atomic.Int32 // CommandGrabActive answers true this many times
}

type pointerFakeClick struct {
	foreground uint64
	point      image.Point
	button     int
}

func (fake *pointerFake) QueueInterest(context.Context) func() (review.Interest, error) {
	interest, err := fake.interest, fake.interestErr
	return func() (review.Interest, error) { return interest, err }
}
func (fake *pointerFake) CapturePointerTarget(_ context.Context, object atspi.ObjectID, zone *atspi.Rectangle, offset int) (atspi.PointerTarget, error) {
	fake.resolved = append(fake.resolved, object)
	fake.zone, fake.offset = zone, offset
	if fake.inactive > 0 {
		fake.inactive--
		return atspi.PointerTarget{}, atspi.ErrOCRGeometry
	}
	return fake.target, fake.targetErr
}
func (fake *pointerFake) ClickItem(_ context.Context, foreground, _ uint64, point image.Point, button int) error {
	if fake.held.Load() > 0 {
		return errors.New("clicked while the shortcut was held")
	}
	fake.clicks = append(fake.clicks, pointerFakeClick{foreground, point, button})
	return fake.clickErr
}
func (fake *pointerFake) ClickPointer(ctx context.Context, point image.Point, button int) error {
	return fake.ClickItem(ctx, 0, 0, point, button)
}
func (fake *pointerFake) CommandGrabActive() bool { return fake.held.Add(-1) >= 0 }
func (fake *pointerFake) AccessibleActions(_ context.Context, object atspi.ObjectID) (atspi.ActionSet, error) {
	set := atspi.ActionSet{Target: atspi.ActionTarget{Object: object}}
	for _, name := range fake.actions {
		set.Actions = append(set.Actions, atspi.AccessibleAction{Name: name})
	}
	return set, nil
}
func (fake *pointerFake) PerformAccessibleAction(_ context.Context, _ atspi.ActionTarget, name string) error {
	fake.performed = append(fake.performed, name)
	return nil
}

func newPointerFake() (*pointerFake, *pointerCommands) {
	fake := &pointerFake{interest: review.Interest{Object: atspi.NewObjectID(":1.5", "/save"), Offset: -1},
		target:  atspi.PointerTarget{Name: "Save", Role: "push button", ScreenBounds: image.Rect(100, 50, 141, 71)},
		actions: []string{"click"}}
	fake.target.Foreground.Client.Window = 77
	fake.target.Window = 77
	return fake, &pointerCommands{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), clicker: fake, targets: fake,
		interest: fake, actions: fake, grab: fake, intent: &pointerIntent{}, requests: make(chan pointerRequest, 4),
		mouseEnabled: func() bool { return true }, say: func(text string) { fake.said = append(fake.said, text) }}
}

func (fake *pointerFake) expect(t *testing.T, clicks []pointerFakeClick, performed, said []string) {
	t.Helper()
	if !reflect.DeepEqual(fake.clicks, clicks) || !reflect.DeepEqual(fake.performed, performed) || !reflect.DeepEqual(fake.said, said) {
		t.Fatalf("clicks %+v, actions %q, said %q; want %+v, %q, %q", fake.clicks, fake.performed, fake.said, clicks, performed, said)
	}
}

func TestPointerCommandsUseTheReviewItem(t *testing.T) {
	center := image.Pt(120, 60)
	for command, want := range map[input.Command]struct {
		button int
		said   string
	}{
		input.PointerLeftClick:  {1, "Clicked Save push button"},
		input.PointerRightClick: {3, "Right clicked Save push button"},
		input.PointerMoveToItem: {0, "Mouse moved to Save push button"},
	} {
		fake, pointer := newPointerFake()
		performPointerCommand(t, pointer, command)
		fake.expect(t, []pointerFakeClick{{77, center, want.button}}, nil, []string{want.said})
		if !pointer.intent.routedTo(center) {
			t.Fatal("Cthulhu's own pointer move counted as the user's")
		}
	}
}

func TestPointerClickWaitsForShortcutRelease(t *testing.T) {
	for _, command := range []input.Command{input.PointerRightClick, input.PointerMoveToItem} {
		fake, pointer := newPointerFake()
		fake.held.Store(4)
		// The window reports itself inactive for a moment after the release.
		fake.inactive = 2
		performPointerCommand(t, pointer, command)
		if len(fake.clicks) != 1 || fake.clickErr != nil {
			t.Fatalf("%s: clicks %+v, said %q", command, fake.clicks, fake.said)
		}
	}
}

func TestPointerClickAimsAtTheReviewedCharacter(t *testing.T) {
	fake, pointer := newPointerFake()
	fake.interest.HasZone, fake.interest.Zone = true, atspi.Rectangle{X: 1, Y: 2, Width: 3, Height: 4}
	fake.interest.HasCharacter, fake.interest.Character = true, 9
	performPointerCommand(t, pointer, input.PointerLeftClick)
	if fake.offset != 9 || fake.zone == nil || *fake.zone != fake.interest.Zone {
		t.Fatalf("offset %d, zone %+v", fake.offset, fake.zone)
	}
}

func TestPointerClickFallsBackOnlyWhenNothingWasPressed(t *testing.T) {
	fake, pointer := newPointerFake()
	fake.targetErr = atspi.ErrOCRGeometry
	performPointerCommand(t, pointer, input.PointerLeftClick)
	fake.expect(t, nil, []string{"click"}, []string{"Activated without the mouse."})

	fake, pointer = newPointerFake()
	fake.targetErr = atspi.ErrOCRGeometry
	performPointerCommand(t, pointer, input.PointerRightClick)
	fake.expect(t, nil, nil, []string{"The mouse cannot reach this item."})

	fake, pointer = newPointerFake()
	fake.clickErr = xorg.ErrPointerUncertain
	performPointerCommand(t, pointer, input.PointerLeftClick)
	fake.expect(t, []pointerFakeClick{{77, image.Pt(120, 60), 1}}, nil, []string{"The click may not have finished."})

	// Wayland has no click support: left still activates, right explains.
	fake, pointer = newPointerFake()
	pointer.clicker = nil
	performPointerCommand(t, pointer, input.PointerLeftClick)
	performPointerCommand(t, pointer, input.PointerRightClick)
	fake.expect(t, nil, []string{"click"}, []string{"Activated without the mouse.", "Mouse control is not available in this session."})
}

func TestPointerClickFollowsTheMouseUntilAnotherKey(t *testing.T) {
	press := func(name string, timestamp uint32) input.Event {
		event := input.NewKeyEvent(10, true, name)
		event.Timestamp = timestamp
		return event
	}
	fake, pointer := newPointerFake()
	mouse := image.Pt(5, 6)
	click := func(timestamp uint32) {
		t.Helper()
		if !pointer.Handle(t.Context(), input.CommandEvent{Command: input.PointerLeftClick, Timestamp: timestamp, Pointer: mouse, PointerKnown: true, Keycode: 10}) {
			t.Fatal("click not handled")
		}
		pointer.perform(t.Context(), <-pointer.requests)
	}
	pointer.intent.observe(input.Event{Motion: true, Pointer: mouse, Timestamp: 80})
	pointer.intent.describe(mouse, "Trash icon")
	// The key press can arrive before or after its own command.
	modifier := press("Insert", 90)
	modifier.Kind = input.KeyModifier
	pointer.intent.observe(modifier)
	pointer.intent.observe(press("KP_Divide", 100))
	click(100)
	pointer.intent.observe(press("KP_Divide", 200))
	click(200)
	pointer.intent.observe(press("KP_Divide", 300))
	click(300)
	atMouse := pointerFakeClick{0, mouse, 1}
	fake.expect(t, []pointerFakeClick{atMouse, atMouse, atMouse}, nil,
		[]string{"Clicked Trash icon", "Clicked Trash icon", "Clicked Trash icon"})

	// Tab chooses the keyboard again, so the click returns to the item.
	pointer.intent.observe(press("Tab", 400))
	fake.clicks, fake.said = nil, nil
	pointer.intent.observe(press("KP_Divide", 500))
	click(500)
	fake.expect(t, []pointerFakeClick{{77, image.Pt(120, 60), 1}}, nil, []string{"Clicked Save push button"})
}

func TestQueuedPointerClickKeepsItsOriginalInterest(t *testing.T) {
	fake, pointer := newPointerFake()
	original := fake.interest.Object
	ctx := t.Context()
	for _, timestamp := range []uint32{100, 120} {
		pointer.Handle(ctx, input.CommandEvent{Command: input.PointerLeftClick, Timestamp: timestamp})
	}
	pointer.perform(ctx, <-pointer.requests)
	fake.interest.Object = atspi.NewObjectID(":1.8", "/dialog/confirm")
	pointer.perform(ctx, <-pointer.requests)
	if want := []atspi.ObjectID{original, original}; !reflect.DeepEqual(fake.resolved, want) {
		t.Fatalf("rapid presses targeted %v, want %v", fake.resolved, want)
	}
}

func performPointerCommand(t *testing.T, pointer *pointerCommands, command input.Command) {
	t.Helper()
	pointer.Handle(t.Context(), input.CommandEvent{Command: command})
	pointer.perform(t.Context(), <-pointer.requests)
}
