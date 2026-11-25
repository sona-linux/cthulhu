// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

// Package touch turns raw touch screen contacts into screen reader gestures.
// It owns no native resources: callers feed timestamped contacts and call
// Tick so timers such as the multi-tap window can expire without new input.
package touch

import (
	"math"
	"time"
)

type Phase int

const (
	Begin Phase = iota
	Update
	End
)

// Event is one contact change. At is a monotonic offset chosen by the caller.
type Event struct {
	Phase Phase
	ID    uint32
	X, Y  float64
	At    time.Duration
}

type Kind int

const (
	None Kind = iota
	Tap
	DoubleTap
	TripleTap
	Hold
	DoubleTapHold
	FlickRight
	FlickLeft
	FlickUp
	FlickDown
	RotateClockwise
	RotateCounterclockwise
	Drag
	Unclear
)

var kindNames = [...]string{"none", "tap", "double tap", "triple tap", "hold", "double tap and hold",
	"flick right", "flick left", "flick up", "flick down", "rotate clockwise",
	"rotate counterclockwise", "drag", "unclear"}

func (kind Kind) String() string {
	if kind < 0 || int(kind) >= len(kindNames) {
		return "unknown"
	}
	return kindNames[kind]
}

// Gesture is a completed gesture. X and Y are where the first finger landed.
type Gesture struct {
	Kind    Kind
	Fingers int
	X, Y    float64
}

type OutputType int

const (
	GestureOutput OutputType = iota
	// ExploreOutput reports the exploring finger's position while it moves.
	ExploreOutput
	// ExploreEndOutput reports that the exploring finger lifted.
	ExploreEndOutput
)

type Output struct {
	Type    OutputType
	Gesture Gesture
	X, Y    float64
}

type Config struct {
	TapDistance    float64       // Path below this is a tap or hold.
	FlickDistance  float64       // Net movement at least this is a flick.
	TapTime        time.Duration // One finger; each extra finger adds TapTimePerFinger.
	FlickTime      time.Duration // One finger; each extra finger adds FlickTimePerFinger.
	HoldTime       time.Duration
	MultiTapWindow time.Duration
	// ExploreDelay is how long one still-down finger waits before exploring,
	// so quick flicks and taps never speak the object under the finger first.
	ExploreDelay       time.Duration
	TapTimePerFinger   time.Duration
	FlickTimePerFinger time.Duration
	RotateDegrees      float64
}

// DefaultConfig scales distances to the screen. The values were tuned on a
// 1920 pixel wide touch screen with a spoken gesture trainer.
func DefaultConfig(screenWidth int) Config {
	width := float64(screenWidth)
	if width <= 0 {
		width = 1920
	}
	return Config{
		TapDistance:        width * 0.02,
		FlickDistance:      width * 0.05,
		TapTime:            300 * time.Millisecond,
		FlickTime:          450 * time.Millisecond,
		HoldTime:           600 * time.Millisecond,
		MultiTapWindow:     350 * time.Millisecond,
		ExploreDelay:       200 * time.Millisecond,
		TapTimePerFinger:   75 * time.Millisecond,
		FlickTimePerFinger: 100 * time.Millisecond,
		RotateDegrees:      35,
	}
}

// maxContacts bounds per-gesture state. Bouncing fingers and palms can add
// more contacts than fingers, so this is well above ten.
const maxContacts = 64

type contact struct {
	id                 uint32
	order              int
	down               bool
	x0, y0, x, y, path float64
}

type Recognizer struct {
	config Config

	contacts   []contact
	active     int
	maxFingers int
	inProgress bool
	start      time.Duration
	exploring  bool
	holdFired  bool
	followsTap bool // This touch began inside the multi-tap window of a pending tap.

	pendingTaps    int
	pendingFingers int
	pendingUntil   time.Duration
	pending        Gesture
}

func New(config Config) *Recognizer {
	return &Recognizer{config: config, contacts: make([]contact, 0, 16)}
}

// Reset forgets every contact and pending tap, for example after the touch
// screen grab is released.
func (r *Recognizer) Reset() {
	config := r.config
	contacts := r.contacts[:0]
	*r = Recognizer{config: config, contacts: contacts}
}

// Exploring reports whether one finger is currently exploring.
func (r *Recognizer) Exploring() bool { return r.exploring }

func (r *Recognizer) find(id uint32) *contact {
	for index := range r.contacts {
		if r.contacts[index].down && r.contacts[index].id == id {
			return &r.contacts[index]
		}
	}
	return nil
}

func (r *Recognizer) reusableSlot() int {
	for index := range r.contacts {
		if !r.contacts[index].down && r.contacts[index].order >= 2 {
			return index
		}
	}
	return -1
}

func (r *Recognizer) first() *contact {
	for index := range r.contacts {
		if r.contacts[index].order == 0 {
			return &r.contacts[index]
		}
	}
	return nil
}

func (r *Recognizer) Feed(event Event) []Output {
	var out []Output
	switch event.Phase {
	case Begin:
		if r.pendingTaps > 0 && !r.inProgress && event.At > r.pendingUntil {
			out = r.flushPending(out)
		}
		if !r.inProgress {
			r.contacts = r.contacts[:0]
			r.active, r.maxFingers, r.exploring, r.holdFired = 0, 0, false, false
			r.inProgress, r.start = true, event.At
			r.followsTap = r.pendingTaps > 0 && event.At <= r.pendingUntil
		}
		if r.find(event.ID) != nil {
			return out
		}
		added := contact{id: event.ID, order: len(r.contacts), down: true,
			x0: event.X, y0: event.Y, x: event.X, y: event.Y}
		if len(r.contacts) < maxContacts {
			r.contacts = append(r.contacts, added)
		} else if slot := r.reusableSlot(); slot >= 0 {
			// Every contact must be tracked so its lift is counted. Reuse a
			// lifted contact, keeping the first two for position and rotation.
			added.order = r.contacts[slot].order
			r.contacts[slot] = added
		} else {
			return out
		}
		r.active++
		if r.active > r.maxFingers {
			r.maxFingers = r.active
		}
	case Update:
		c := r.find(event.ID)
		if c == nil {
			return out
		}
		c.path += math.Hypot(event.X-c.x, event.Y-c.y)
		c.x, c.y = event.X, event.Y
		if r.exploring && c.order == 0 {
			out = append(out, Output{Type: ExploreOutput, X: c.x, Y: c.y})
		}
		// A finger that moves slowly away from the tap position, right after a
		// tap, explores instead of waiting to become a double tap and hold.
		if !r.exploring && r.followsTap && r.maxFingers == 1 && c.path >= r.config.TapDistance &&
			event.At-r.start >= r.config.ExploreDelay {
			out = r.startExplore(out, c)
		}
	case End:
		c := r.find(event.ID)
		if c == nil {
			return out
		}
		c.down = false
		r.active--
		if r.active <= 0 {
			out = r.finish(event.At, out)
		}
	}
	return out
}

// Tick runs timers. Call it regularly, for example every 30 milliseconds.
func (r *Recognizer) Tick(now time.Duration) []Output {
	var out []Output
	if r.inProgress && !r.exploring && !r.holdFired && r.active == 1 && r.maxFingers == 1 {
		elapsed := now - r.start
		c := r.first()
		if c != nil && c.down {
			if r.followsTap {
				if elapsed >= r.config.HoldTime && c.path < r.config.TapDistance {
					r.holdFired = true
					r.pendingTaps = 0
					out = append(out, Output{Type: GestureOutput,
						Gesture: Gesture{Kind: DoubleTapHold, Fingers: 1, X: c.x0, Y: c.y0}})
				}
			} else if elapsed >= r.config.ExploreDelay {
				out = r.startExplore(out, c)
			}
		}
	}
	if r.pendingTaps > 0 && !r.inProgress && now > r.pendingUntil {
		out = r.flushPending(out)
	}
	return out
}

func (r *Recognizer) startExplore(out []Output, c *contact) []Output {
	if r.pendingTaps > 0 {
		out = r.flushPending(out)
	}
	r.exploring, r.followsTap = true, false
	return append(out, Output{Type: ExploreOutput, X: c.x, Y: c.y})
}

func (r *Recognizer) flushPending(out []Output) []Output {
	gesture := r.pending
	switch r.pendingTaps {
	case 2:
		gesture.Kind = DoubleTap
	default:
		gesture.Kind = Tap
	}
	r.pendingTaps = 0
	return append(out, Output{Type: GestureOutput, Gesture: gesture})
}

func (r *Recognizer) finish(at time.Duration, out []Output) []Output {
	r.inProgress = false
	if r.exploring {
		r.exploring = false
		c := r.first()
		output := Output{Type: ExploreEndOutput}
		if c != nil {
			output.X, output.Y = c.x, c.y
		}
		return append(out, output)
	}
	if r.holdFired {
		return out
	}
	gesture := r.classify(at)
	follows := r.followsTap && gesture.Fingers == r.pendingFingers
	if follows && gesture.Kind == Tap {
		r.pendingTaps++
		r.pendingUntil = at + r.config.MultiTapWindow
		if r.pendingTaps == 3 {
			r.pendingTaps = 0
			gesture.X, gesture.Y = r.pending.X, r.pending.Y
			gesture.Kind = TripleTap
			out = append(out, Output{Type: GestureOutput, Gesture: gesture})
		}
		return out
	}
	if follows && gesture.Kind == Hold && r.pendingTaps == 1 {
		r.pendingTaps = 0
		gesture.Kind = DoubleTapHold
		return append(out, Output{Type: GestureOutput, Gesture: gesture})
	}
	if r.pendingTaps > 0 {
		out = r.flushPending(out)
	}
	if gesture.Kind == Tap {
		r.pending, r.pendingTaps, r.pendingFingers = gesture, 1, gesture.Fingers
		r.pendingUntil = at + r.config.MultiTapWindow
		return out
	}
	return append(out, Output{Type: GestureOutput, Gesture: gesture})
}

func (r *Recognizer) classify(at time.Duration) Gesture {
	gesture := Gesture{Kind: Unclear, Fingers: r.maxFingers}
	var dx, dy, path float64
	for _, c := range r.contacts {
		dx += c.x - c.x0
		dy += c.y - c.y0
		path += c.path
	}
	if n := float64(len(r.contacts)); n > 0 {
		dx, dy, path = dx/n, dy/n, path/n
	}
	if c := r.first(); c != nil {
		gesture.X, gesture.Y = c.x0, c.y0
	}
	// Extra fingers land and lift less together, but cap the allowance so a
	// many finger hold never counts as a tap.
	extra := time.Duration(min(max(gesture.Fingers-1, 0), 3))
	tapTime := r.config.TapTime + extra*r.config.TapTimePerFinger
	flickTime := r.config.FlickTime + extra*r.config.FlickTimePerFinger
	elapsed := at - r.start
	distance := math.Hypot(dx, dy)

	if gesture.Fingers == 2 && len(r.contacts) >= 2 {
		a, b := r.contacts[0], r.contacts[1]
		turn := math.Atan2(b.y-a.y, b.x-a.x) - math.Atan2(b.y0-a.y0, b.x0-a.x0)
		for turn > math.Pi {
			turn -= 2 * math.Pi
		}
		for turn < -math.Pi {
			turn += 2 * math.Pi
		}
		degrees := turn * 180 / math.Pi
		// Screen y grows downward, so a positive turn looks clockwise.
		if math.Abs(degrees) >= r.config.RotateDegrees && distance < r.config.FlickDistance*1.5 {
			if degrees > 0 {
				gesture.Kind = RotateClockwise
			} else {
				gesture.Kind = RotateCounterclockwise
			}
			return gesture
		}
	}
	switch {
	case path < r.config.TapDistance:
		if elapsed < tapTime {
			gesture.Kind = Tap
		} else if elapsed >= r.config.HoldTime {
			gesture.Kind = Hold
		}
	case distance >= r.config.FlickDistance && elapsed < flickTime:
		if math.Abs(dx) > math.Abs(dy) {
			if dx > 0 {
				gesture.Kind = FlickRight
			} else {
				gesture.Kind = FlickLeft
			}
		} else if dy > 0 {
			gesture.Kind = FlickDown
		} else {
			gesture.Kind = FlickUp
		}
	case elapsed >= flickTime:
		gesture.Kind = Drag
	}
	return gesture
}
