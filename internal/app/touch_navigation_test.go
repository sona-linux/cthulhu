// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"testing"

	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/touch"
)

func g(kind touch.Kind, fingers int) touch.Gesture {
	return touch.Gesture{Kind: kind, Fingers: fingers}
}

// toMode taps three fingers until nav is in mode.
func toMode(t *testing.T, nav *touchNavigation, mode touchMode) {
	t.Helper()
	for range touchModeCount {
		if nav.mode == mode {
			return
		}
		nav.gesture(g(touch.Tap, 3), false)
	}
	t.Fatalf("could not reach %s", mode.label())
}

func expect(t *testing.T, nav *touchNavigation, want map[touch.Gesture]touchAction) {
	t.Helper()
	for gesture, action := range want {
		if got := nav.gesture(gesture, nav.mode == touchBrowseMode && nav.autoBrowse); got != action {
			t.Errorf("%s: %d finger %s = %+v, want %+v", nav.mode.label(), gesture.Fingers, gesture.Kind, got, action)
		}
	}
}

func TestBehaviorNavigationModeIsTheDefaultAndMovesByItem(t *testing.T) {
	nav := newTouchNavigation()
	if nav.mode != touchNavigationMode {
		t.Fatalf("default mode = %s", nav.mode.label())
	}
	expect(t, nav, map[touch.Gesture]touchAction{
		g(touch.FlickRight, 1): touchCmd(input.ObjectNextItem), g(touch.FlickLeft, 1): touchCmd(input.ObjectPreviousItem),
		g(touch.FlickDown, 1): {scroll: 3}, g(touch.FlickUp, 1): {scroll: -3},
	})
	if got := nav.gesture(g(touch.DoubleTap, 1), false).command; got != input.ObjectActivate {
		t.Fatalf("double tap after an item move = %q", got)
	}
	for _, step := range []struct {
		label    string
		down, up touchAction
	}{
		{"Windows", touchAction{i3: "focus next"}, touchAction{i3: "focus prev"}},
		{"Workspaces", touchAction{i3: "workspace next"}, touchAction{i3: "workspace prev"}},
		{"Notifications", touchCmd(input.PresentNextNotification), touchCmd(input.PresentPreviousNotification)},
		{"Scroll", touchAction{scroll: 3}, touchAction{scroll: -3}},
	} {
		if got := nav.gesture(g(touch.RotateClockwise, 2), false).announce; got != step.label {
			t.Fatalf("navigation rotor = %q, want %q", got, step.label)
		}
		expect(t, nav, map[touch.Gesture]touchAction{g(touch.FlickDown, 1): step.down, g(touch.FlickUp, 1): step.up})
		if got := nav.gesture(g(touch.FlickRight, 1), false).command; got != input.ObjectNextItem {
			t.Fatalf("flick right must stay next item with %s, got %q", step.label, got)
		}
	}
}

func TestBehaviorTextModeRotorChoosesTheUnit(t *testing.T) {
	nav := newTouchNavigation()
	toMode(t, nav, touchTextMode)
	expect(t, nav, map[touch.Gesture]touchAction{
		g(touch.FlickRight, 1): touchCmd(input.ReviewNextLine), g(touch.FlickLeft, 1): touchCmd(input.ReviewPreviousLine),
		g(touch.FlickDown, 1): touchCmd(input.ReviewCurrentLine), g(touch.FlickUp, 1): touchCmd(input.ReviewSpellLine),
	})
	if got := nav.gesture(g(touch.RotateClockwise, 2), false).announce; got != "Words" {
		t.Fatalf("text rotor after lines = %q", got)
	}
	expect(t, nav, map[touch.Gesture]touchAction{
		g(touch.FlickRight, 1): touchCmd(input.ReviewNextWord), g(touch.FlickLeft, 1): touchCmd(input.ReviewPreviousWord),
		g(touch.FlickDown, 1): touchCmd(input.ReviewCurrentWord), g(touch.FlickUp, 1): touchCmd(input.ReviewSpellWord),
	})
	if got := nav.gesture(g(touch.RotateClockwise, 2), false).announce; got != "Characters" {
		t.Fatalf("text rotor after words = %q", got)
	}
	expect(t, nav, map[touch.Gesture]touchAction{
		g(touch.FlickRight, 1): touchCmd(input.ReviewNextCharacter), g(touch.FlickLeft, 1): touchCmd(input.ReviewPreviousCharacter),
		g(touch.FlickDown, 1): touchCmd(input.ReviewCurrentCharacter), g(touch.FlickUp, 1): touchCmd(input.ReviewPhoneticCharacter),
	})
	if got := nav.gesture(g(touch.RotateClockwise, 2), false).announce; got != "Lines" {
		t.Fatalf("text rotor must wrap, got %q", got)
	}
}

func TestBehaviorEachModeKeepsItsOwnRotorPosition(t *testing.T) {
	nav := newTouchNavigation()
	nav.gesture(g(touch.RotateClockwise, 2), false) // navigation: Windows
	toMode(t, nav, touchTextMode)
	if got := nav.gesture(g(touch.FlickRight, 1), false).command; got != input.ReviewNextLine {
		t.Fatalf("text mode must start on lines, got %q", got)
	}
	toMode(t, nav, touchNavigationMode)
	if got := nav.gesture(g(touch.FlickDown, 1), false).i3; got != "focus next" {
		t.Fatalf("navigation mode must remember Windows, got %+v", nav.gesture(g(touch.FlickDown, 1), false))
	}
}

func TestBehaviorBrowseModeFollowsWebPagesUnlessChosenByHand(t *testing.T) {
	nav := newTouchNavigation()
	if got := nav.gesture(g(touch.FlickDown, 1), true).command; got != input.DocumentNextHeading {
		t.Fatalf("a web page must enter browse mode on headings, got %q", got)
	}
	expect(t, nav, map[touch.Gesture]touchAction{
		g(touch.FlickRight, 1): touchCmd(input.DocumentCaretNextLine), g(touch.FlickLeft, 1): touchCmd(input.DocumentCaretPreviousLine),
		g(touch.FlickUp, 1): touchCmd(input.DocumentPreviousHeading),
	})
	if got := nav.gesture(g(touch.DoubleTap, 1), true).command; got != input.DocumentActivate {
		t.Fatalf("double tap after a browse move = %q", got)
	}
	if got := nav.gesture(g(touch.RotateClockwise, 2), true).announce; got != "Links" {
		t.Fatalf("browse rotor after headings = %q", got)
	}
	if got := nav.gesture(g(touch.FlickUp, 1), true).command; got != input.DocumentPreviousLink {
		t.Fatalf("flick up on links = %q", got)
	}
	if got := nav.gesture(g(touch.FlickRight, 1), true).command; got != input.DocumentCaretNextLine {
		t.Fatalf("flick right must stay page order with links chosen, got %q", got)
	}
	nav.gesture(g(touch.Tap, 2), false) // leaving the page
	if nav.mode != touchNavigationMode {
		t.Fatalf("leaving the web page must leave automatic browse mode, mode = %s", nav.mode.label())
	}
	toMode(t, nav, touchBrowseMode)
	nav.gesture(g(touch.Tap, 2), false)
	if nav.mode != touchBrowseMode {
		t.Fatalf("browse mode chosen by hand must stay, mode = %s", nav.mode.label())
	}
}

func TestBehaviorObjectModeWalksTheTreeWithoutARotor(t *testing.T) {
	nav := newTouchNavigation()
	toMode(t, nav, touchObjectMode)
	expect(t, nav, map[touch.Gesture]touchAction{
		g(touch.FlickRight, 1): touchCmd(input.ObjectNextSibling), g(touch.FlickLeft, 1): touchCmd(input.ObjectPreviousSibling),
		g(touch.FlickUp, 1): touchCmd(input.ObjectParent), g(touch.FlickDown, 1): touchCmd(input.ObjectFirstChild),
	})
	if got := nav.gesture(g(touch.RotateClockwise, 2), false).announce; got != "Object mode has no rotor" {
		t.Fatalf("object mode rotor = %q", got)
	}
}

func TestBehaviorSpeechModeRotorChangesCategory(t *testing.T) {
	nav := newTouchNavigation()
	toMode(t, nav, touchSpeechMode)
	expect(t, nav, map[touch.Gesture]touchAction{
		g(touch.FlickRight, 1): touchCmd(input.SelectNextSpeechSetting), g(touch.FlickLeft, 1): touchCmd(input.SelectPreviousSpeechSetting),
		g(touch.FlickUp, 1): touchCmd(input.IncreaseSpeechSetting), g(touch.FlickDown, 1): touchCmd(input.DecreaseSpeechSetting),
		g(touch.RotateClockwise, 2):        touchCmd(input.SelectNextSpeechCategory),
		g(touch.RotateCounterclockwise, 2): touchCmd(input.SelectPreviousSpeechCategory),
		g(touch.DoubleTap, 1):              touchCmd(input.SaveSpeechSettings),
	})
}

func TestBehaviorThreeFingerTapVisitsEveryModeInOrder(t *testing.T) {
	nav := newTouchNavigation()
	var heard []string
	for range touchModeCount {
		heard = append(heard, nav.gesture(g(touch.Tap, 3), false).announce)
	}
	want := []string{"Text mode", "Browse mode", "Object mode", "Speech settings mode", "Navigation mode"}
	for i := range want {
		if heard[i] != want[i] {
			t.Fatalf("modes = %v, want %v", heard, want)
		}
	}
}

func TestBehaviorNoTwoModesShareARotorList(t *testing.T) {
	owner := map[string]touchMode{}
	for mode, setup := range touchModes {
		seen := map[string]bool{}
		for _, unit := range setup.rotor {
			if seen[unit.label] {
				t.Fatalf("%s lists %q twice", touchMode(mode).label(), unit.label)
			}
			seen[unit.label] = true
			if other, ok := owner[unit.label]; ok {
				t.Fatalf("%q is in both %s and %s", unit.label, other.label(), touchMode(mode).label())
			}
			owner[unit.label] = touchMode(mode)
		}
	}
}

func TestBehaviorSharedGesturesMeanTheSameInEveryMode(t *testing.T) {
	nav := newTouchNavigation()
	for range touchModeCount {
		expect(t, nav, map[touch.Gesture]touchAction{
			g(touch.Tap, 2):        {stopSpeech: true},
			g(touch.TripleTap, 2):  {key: touchKeyEscape},
			g(touch.FlickRight, 3): {key: touchKeyTab},
			g(touch.FlickLeft, 3):  {key: touchKeyShiftTab},
			g(touch.FlickDown, 3):  touchCmd(input.ReadAll),
			g(touch.FlickUp, 3):    touchCmd(input.PresentWindowTitle),
			g(touch.Tap, 4):        touchCmd(input.PresentLastNotification),
			g(touch.DoubleTap, 4):  touchCmd(input.ShowNotificationList),
		})
		nav.gesture(g(touch.Tap, 3), false)
	}
}

func TestBehaviorDoubleTapActivatesWhatWasLastMoved(t *testing.T) {
	nav := newTouchNavigation()
	if got := nav.gesture(g(touch.DoubleTap, 1), false).announce; got != "Nothing to activate" {
		t.Fatalf("double tap before anything = %q", got)
	}
	nav.explored()
	if action := nav.gesture(g(touch.DoubleTap, 1), false); !action.clickPoint {
		t.Fatalf("double tap after exploring must click the point: %+v", action)
	}
	if action := nav.gesture(g(touch.DoubleTapHold, 1), false); !action.rightClickPoint {
		t.Fatalf("double tap and hold after exploring must right click: %+v", action)
	}
	nav.gesture(g(touch.FlickRight, 3), false)
	if got := nav.gesture(g(touch.DoubleTap, 1), false).command; got != input.ObjectActivate {
		t.Fatalf("double tap after Tab = %q", got)
	}
	if got := nav.gesture(g(touch.DoubleTapHold, 1), false).key; got != touchKeyMenu {
		t.Fatalf("double tap and hold after Tab must press the menu key, got %d", got)
	}
	if action := nav.gesture(g(touch.Hold, 4), false); action != (touchAction{}) {
		t.Fatalf("unbound gestures must do nothing: %+v", action)
	}
}
