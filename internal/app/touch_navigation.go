// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/touch"
)

// Touch gestures map to Cthulhu's keyboard commands so a touch user and a
// keyboard user reach the same features. Rules, from tester feedback:
//   - Within a mode, every gesture does one thing.
//   - Gestures shared by all modes mean the same thing everywhere.
//   - Every mode has its own rotor: turning two fingers chooses what that
//     mode's flicks do, and no two modes share a rotor list.
// See docs/touch-support.md for the full table.

// touchMode decides what flicks and the rotor do. A three finger tap moves to
// the next mode.
type touchMode int

const (
	// touchNavigationMode is the default, like TalkBack: flick right and left
	// move item by item; the rotor chooses what flick down and up do.
	touchNavigationMode touchMode = iota
	// touchTextMode reviews screen text by the rotor's unit.
	touchTextMode
	// touchBrowseMode reads a web page: right and left in page order, down
	// and up by the rotor's element type. It is entered by itself when browse
	// mode becomes active.
	touchBrowseMode
	// touchObjectMode walks the object tree: siblings, parent and children.
	touchObjectMode
	// touchSpeechMode chooses and changes speech settings.
	touchSpeechMode
	touchModeCount
)

func (mode touchMode) label() string {
	return i18n.T([...]string{"Navigation mode", "Text mode", "Browse mode", "Object mode",
		"Speech settings mode"}[mode])
}

// touchFlick names one flick.
type touchFlick struct {
	kind    touch.Kind
	fingers int
}

var (
	flickRight = touchFlick{touch.FlickRight, 1}
	flickLeft  = touchFlick{touch.FlickLeft, 1}
	flickDown  = touchFlick{touch.FlickDown, 1}
	flickUp    = touchFlick{touch.FlickUp, 1}
)

// touchKey is a key press synthesized for a gesture.
type touchKey int

const (
	touchNoKey touchKey = iota
	touchKeyTab
	touchKeyShiftTab
	touchKeyEscape
	touchKeyMenu // the context menu key
)

// touchAction is what one recognized gesture asks for.
type touchAction struct {
	command  input.Command
	key      touchKey
	i3       string // a window-management command, such as "workspace next"
	scroll   int    // mouse wheel steps at the explored point: positive is down
	announce string
	// clickPoint and rightClickPoint act at the explored point.
	clickPoint, rightClickPoint bool
	stopSpeech                  bool
	speakAtPoint                bool // a one finger tap
}

func touchCmd(command input.Command) touchAction { return touchAction{command: command} }

// touchRotorUnit is one rotor choice: a name and what it makes flicks do.
type touchRotorUnit struct {
	label  string
	flicks map[touchFlick]touchAction
}

// touchModeSetup is one mode: flicks that never change, plus its own rotor.
type touchModeSetup struct {
	flicks map[touchFlick]touchAction
	rotor  []touchRotorUnit
}

var touchModes = [touchModeCount]touchModeSetup{
	touchNavigationMode: {
		flicks: map[touchFlick]touchAction{
			flickRight: touchCmd(input.ObjectNextItem), flickLeft: touchCmd(input.ObjectPreviousItem),
		},
		rotor: []touchRotorUnit{
			{"Scroll", map[touchFlick]touchAction{flickDown: {scroll: 3}, flickUp: {scroll: -3}}},
			{"Windows", map[touchFlick]touchAction{flickDown: {i3: "focus next"}, flickUp: {i3: "focus prev"}}},
			{"Workspaces", map[touchFlick]touchAction{flickDown: {i3: "workspace next"}, flickUp: {i3: "workspace prev"}}},
			{"Notifications", map[touchFlick]touchAction{
				flickDown: touchCmd(input.PresentNextNotification), flickUp: touchCmd(input.PresentPreviousNotification)}},
		},
	},
	touchTextMode: {
		rotor: []touchRotorUnit{
			{"Lines", map[touchFlick]touchAction{
				flickRight: touchCmd(input.ReviewNextLine), flickLeft: touchCmd(input.ReviewPreviousLine),
				flickDown: touchCmd(input.ReviewCurrentLine), flickUp: touchCmd(input.ReviewSpellLine)}},
			{"Words", map[touchFlick]touchAction{
				flickRight: touchCmd(input.ReviewNextWord), flickLeft: touchCmd(input.ReviewPreviousWord),
				flickDown: touchCmd(input.ReviewCurrentWord), flickUp: touchCmd(input.ReviewSpellWord)}},
			{"Characters", map[touchFlick]touchAction{
				flickRight: touchCmd(input.ReviewNextCharacter), flickLeft: touchCmd(input.ReviewPreviousCharacter),
				flickDown: touchCmd(input.ReviewCurrentCharacter), flickUp: touchCmd(input.ReviewPhoneticCharacter)}},
		},
	},
	touchBrowseMode: {
		// Right and left read in page order, like the Down and Up arrows in
		// browse mode; down and up move by the rotor's element type.
		flicks: map[touchFlick]touchAction{
			flickRight: touchCmd(input.DocumentCaretNextLine), flickLeft: touchCmd(input.DocumentCaretPreviousLine),
		},
		rotor: browseRotor([]struct {
			label          string
			next, previous input.Command
		}{
			{"Headings", input.DocumentNextHeading, input.DocumentPreviousHeading},
			{"Links", input.DocumentNextLink, input.DocumentPreviousLink},
			{"Buttons", input.DocumentNextButton, input.DocumentPreviousButton},
			{"Form fields", input.DocumentNextFormField, input.DocumentPreviousFormField},
			{"Landmarks", input.DocumentNextLandmark, input.DocumentPreviousLandmark},
			{"Tables", input.DocumentNextTable, input.DocumentPreviousTable},
			{"Lists", input.DocumentNextList, input.DocumentPreviousList},
			{"List items", input.DocumentNextListItem, input.DocumentPreviousListItem},
			{"Paragraphs", input.DocumentNextParagraph, input.DocumentPreviousParagraph},
			{"Images", input.DocumentNextImage, input.DocumentPreviousImage},
			{"Check boxes", input.DocumentNextCheckBox, input.DocumentPreviousCheckBox},
			{"Combo boxes", input.DocumentNextComboBox, input.DocumentPreviousComboBox},
			{"Radio buttons", input.DocumentNextRadioButton, input.DocumentPreviousRadioButton},
			{"Clickables", input.DocumentNextClickable, input.DocumentPreviousClickable},
		}),
	},
	touchObjectMode: {
		flicks: map[touchFlick]touchAction{
			flickRight: touchCmd(input.ObjectNextSibling), flickLeft: touchCmd(input.ObjectPreviousSibling),
			flickUp: touchCmd(input.ObjectParent), flickDown: touchCmd(input.ObjectFirstChild),
		},
	},
	touchSpeechMode: {
		// The rotor here moves between Cthulhu's own setting categories.
		flicks: map[touchFlick]touchAction{
			flickRight: touchCmd(input.SelectNextSpeechSetting), flickLeft: touchCmd(input.SelectPreviousSpeechSetting),
			flickUp: touchCmd(input.IncreaseSpeechSetting), flickDown: touchCmd(input.DecreaseSpeechSetting),
		},
	},
}

func browseRotor(units []struct {
	label          string
	next, previous input.Command
}) []touchRotorUnit {
	rotor := make([]touchRotorUnit, len(units))
	for i, unit := range units {
		rotor[i] = touchRotorUnit{unit.label, map[touchFlick]touchAction{
			flickDown: touchCmd(unit.next), flickUp: touchCmd(unit.previous)}}
	}
	return rotor
}

// touchLast records what the user last moved, so a double tap activates it.
type touchLast int

const (
	touchLastNone   touchLast = iota
	touchLastPoint            // explored with a finger: click where it was
	touchLastObject           // an object, review or focus: its default action
	touchLastBrowse           // the browse mode cursor on a web page
)

// touchNavigation maps gestures to actions and owns the mode and each
// mode's rotor position. It has no devices or speech, so it is testable.
type touchNavigation struct {
	mode        touchMode
	rotor       [touchModeCount]int
	last        touchLast
	wasBrowsing bool
	// autoBrowse is set when browse mode was entered by itself; only then
	// does leaving the web page leave it.
	autoBrowse bool
}

func newTouchNavigation() *touchNavigation { return &touchNavigation{} }

// explored records that a finger explored or tapped a point.
func (nav *touchNavigation) explored() { nav.last = touchLastPoint }

// follow enters browse mode when a web page gains browse mode and leaves it
// when browse mode ends, as NVDA does, unless the user chose it by hand.
func (nav *touchNavigation) follow(browsing bool) {
	if browsing && !nav.wasBrowsing {
		nav.mode, nav.autoBrowse = touchBrowseMode, true
	} else if !browsing && nav.mode == touchBrowseMode && nav.autoBrowse {
		nav.mode, nav.autoBrowse = touchNavigationMode, false
	}
	nav.wasBrowsing = browsing
}

func (nav *touchNavigation) nextMode() touchAction {
	nav.mode = (nav.mode + 1) % touchModeCount
	nav.autoBrowse = false
	return touchAction{announce: nav.mode.label()}
}

func (nav *touchNavigation) turn(clockwise bool) touchAction {
	if nav.mode == touchSpeechMode {
		if clockwise {
			return touchCmd(input.SelectNextSpeechCategory)
		}
		return touchCmd(input.SelectPreviousSpeechCategory)
	}
	rotor := touchModes[nav.mode].rotor
	if len(rotor) == 0 {
		return touchAction{announce: i18n.Format("{0} has no rotor", nav.mode.label())}
	}
	step := 1
	if !clockwise {
		step = len(rotor) - 1
	}
	nav.rotor[nav.mode] = (nav.rotor[nav.mode] + step) % len(rotor)
	return touchAction{announce: i18n.T(rotor[nav.rotor[nav.mode]].label)}
}

// flick finds a flick in the current rotor unit, then in the mode itself.
func (nav *touchNavigation) flick(flick touchFlick) (touchAction, bool) {
	setup := touchModes[nav.mode]
	if len(setup.rotor) > 0 {
		if action, ok := setup.rotor[nav.rotor[nav.mode]].flicks[flick]; ok {
			return action, true
		}
	}
	action, ok := setup.flicks[flick]
	return action, ok
}

// gesture maps one gesture. browsing reports whether browse mode is active
// on a web page right now.
func (nav *touchNavigation) gesture(gesture touch.Gesture, browsing bool) touchAction {
	nav.follow(browsing)
	if action, ok := nav.flick(touchFlick{gesture.Kind, gesture.Fingers}); ok {
		switch {
		case nav.mode == touchBrowseMode && action.command != "":
			nav.last = touchLastBrowse
		case nav.mode != touchSpeechMode && (action.command != "" || action.i3 != ""):
			nav.last = touchLastObject
		}
		return action
	}
	switch gesture.Fingers {
	case 1:
		switch gesture.Kind {
		case touch.Tap:
			nav.last = touchLastPoint
			return touchAction{speakAtPoint: true}
		case touch.DoubleTap:
			if nav.mode == touchSpeechMode {
				return touchCmd(input.SaveSpeechSettings)
			}
			switch nav.last {
			case touchLastPoint:
				return touchAction{clickPoint: true}
			case touchLastBrowse:
				return touchCmd(input.DocumentActivate)
			case touchLastObject:
				return touchCmd(input.ObjectActivate)
			}
			return touchAction{announce: i18n.T("Nothing to activate")}
		case touch.DoubleTapHold:
			if nav.last == touchLastPoint {
				return touchAction{rightClickPoint: true}
			}
			return touchAction{key: touchKeyMenu}
		}
	case 2:
		switch gesture.Kind {
		case touch.Tap:
			return touchAction{stopSpeech: true}
		case touch.TripleTap:
			return touchAction{key: touchKeyEscape}
		case touch.RotateClockwise:
			return nav.turn(true)
		case touch.RotateCounterclockwise:
			return nav.turn(false)
		}
	case 3:
		switch gesture.Kind {
		case touch.Tap:
			return nav.nextMode()
		case touch.FlickRight:
			nav.last = touchLastObject
			return touchAction{key: touchKeyTab}
		case touch.FlickLeft:
			nav.last = touchLastObject
			return touchAction{key: touchKeyShiftTab}
		case touch.FlickDown:
			return touchCmd(input.ReadAll)
		case touch.FlickUp:
			return touchCmd(input.PresentWindowTitle)
		}
	case 4:
		switch gesture.Kind {
		case touch.Tap:
			return touchCmd(input.PresentLastNotification)
		case touch.DoubleTap:
			return touchCmd(input.ShowNotificationList)
		}
	}
	return touchAction{}
}
