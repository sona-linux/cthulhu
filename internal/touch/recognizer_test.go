// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package touch

import (
	"math"
	"testing"
	"time"
)

const ms = time.Millisecond

// player feeds scripted contacts and ticks every 10 ms like the live loop.
type player struct {
	t   *testing.T
	r   *Recognizer
	now time.Duration
	out []Output
}

func newPlayer(t *testing.T) *player {
	return &player{t: t, r: New(DefaultConfig(1920))}
}

func (p *player) wait(d time.Duration) {
	for end := p.now + d; p.now < end; {
		p.now += 10 * ms
		p.out = append(p.out, p.r.Tick(p.now)...)
	}
}

func (p *player) feed(phase Phase, id uint32, x, y float64) {
	p.out = append(p.out, p.r.Feed(Event{Phase: phase, ID: id, X: x, Y: y, At: p.now})...)
}

// stroke moves fingers from their start points by dx, dy over d, then lifts.
func (p *player) stroke(fingers int, x, y, dx, dy float64, d time.Duration) {
	for f := 0; f < fingers; f++ {
		p.feed(Begin, uint32(100+f), x+float64(f)*80, y)
	}
	steps := max(int(d/(10*ms)), 1)
	for s := 1; s <= steps; s++ {
		p.wait(10 * ms)
		for f := 0; f < fingers; f++ {
			p.feed(Update, uint32(100+f), x+float64(f)*80+dx*float64(s)/float64(steps), y+dy*float64(s)/float64(steps))
		}
	}
	for f := 0; f < fingers; f++ {
		p.feed(End, uint32(100+f), 0, 0)
	}
}

func (p *player) tap(fingers int) { p.stroke(fingers, 500, 500, 0, 0, 50*ms) }

func (p *player) gestures() []Gesture {
	var list []Gesture
	for _, o := range p.out {
		if o.Type == GestureOutput {
			list = append(list, o.Gesture)
		}
	}
	return list
}

func (p *player) expectOnly(kind Kind, fingers int) {
	p.t.Helper()
	p.wait(500 * ms)
	got := p.gestures()
	if len(got) != 1 || got[0].Kind != kind || got[0].Fingers != fingers {
		p.t.Fatalf("want one %d finger %s, got %+v", fingers, kind, got)
	}
}

func TestBehaviorTapsWaitForTheMultiTapWindow(t *testing.T) {
	for _, tc := range []struct {
		taps, fingers int
		kind          Kind
	}{
		{1, 1, Tap}, {2, 1, DoubleTap}, {3, 1, TripleTap},
		{1, 2, Tap}, {2, 2, DoubleTap}, {3, 2, TripleTap},
		{1, 3, Tap}, {2, 3, DoubleTap}, {1, 4, Tap},
	} {
		p := newPlayer(t)
		for i := 0; i < tc.taps; i++ {
			if i > 0 {
				p.wait(120 * ms)
			}
			p.tap(tc.fingers)
		}
		p.expectOnly(tc.kind, tc.fingers)
	}
}

func TestBehaviorFlicksInEveryDirection(t *testing.T) {
	for _, tc := range []struct {
		dx, dy float64
		kind   Kind
	}{{400, 0, FlickRight}, {-400, 0, FlickLeft}, {0, -400, FlickUp}, {0, 400, FlickDown}} {
		for fingers := 1; fingers <= 4; fingers++ {
			p := newPlayer(t)
			p.stroke(fingers, 800, 600, tc.dx, tc.dy, 100*ms)
			p.expectOnly(tc.kind, fingers)
		}
	}
}

func TestBehaviorOneFingerHoldExploresInsteadOfGesturing(t *testing.T) {
	p := newPlayer(t)
	p.feed(Begin, 1, 300, 300)
	p.wait(250 * ms)
	if !p.r.Exploring() {
		t.Fatal("finger held past the explore delay should explore")
	}
	p.feed(Update, 1, 600, 300)
	p.feed(End, 1, 0, 0)
	p.wait(500 * ms)
	var explores, ends int
	for _, o := range p.out {
		switch o.Type {
		case ExploreOutput:
			explores++
		case ExploreEndOutput:
			ends++
		}
	}
	if explores != 2 || ends != 1 || len(p.gestures()) != 0 {
		t.Fatalf("want 2 explore positions, 1 end and no gesture, got %+v", p.out)
	}
}

func TestBehaviorQuickFlickNeverExplores(t *testing.T) {
	p := newPlayer(t)
	p.stroke(1, 800, 600, 400, 0, 120*ms)
	p.wait(500 * ms)
	for _, o := range p.out {
		if o.Type == ExploreOutput {
			t.Fatalf("a quick flick must not speak what is under the finger: %+v", p.out)
		}
	}
}

func TestBehaviorDoubleTapAndHoldFiresWhileStillDown(t *testing.T) {
	p := newPlayer(t)
	p.tap(1)
	p.wait(100 * ms)
	p.feed(Begin, 7, 500, 500)
	p.wait(700 * ms)
	got := p.gestures()
	if len(got) != 1 || got[0].Kind != DoubleTapHold {
		t.Fatalf("want double tap and hold before lifting, got %+v", got)
	}
	p.feed(End, 7, 0, 0)
	p.wait(500 * ms)
	if len(p.gestures()) != 1 {
		t.Fatalf("lifting after double tap and hold must add nothing, got %+v", p.gestures())
	}
}

func TestBehaviorMultiFingerHold(t *testing.T) {
	p := newPlayer(t)
	p.stroke(2, 500, 500, 0, 0, 900*ms)
	p.expectOnly(Hold, 2)
}

func TestBehaviorTwoFingerRotation(t *testing.T) {
	for _, tc := range []struct {
		degrees float64
		kind    Kind
	}{{60, RotateClockwise}, {-60, RotateCounterclockwise}} {
		p := newPlayer(t)
		cx, cy, radius := 900.0, 600.0, 100.0
		p.feed(Begin, 1, cx-radius, cy)
		p.feed(Begin, 2, cx+radius, cy)
		for s := 1; s <= 12; s++ {
			p.wait(10 * ms)
			a := tc.degrees * float64(s) / 12 * math.Pi / 180
			p.feed(Update, 1, cx-radius*math.Cos(a), cy-radius*math.Sin(a))
			p.feed(Update, 2, cx+radius*math.Cos(a), cy+radius*math.Sin(a))
		}
		p.feed(End, 1, 0, 0)
		p.feed(End, 2, 0, 0)
		p.expectOnly(tc.kind, 2)
	}
}

func TestBehaviorTenFingersAndBouncingContactsStayBounded(t *testing.T) {
	p := newPlayer(t)
	for id := uint32(1); id <= 10; id++ {
		p.feed(Begin, id, float64(id)*100, 500)
	}
	// Bounces: a finger briefly lifts and lands again as a new contact. Far
	// more contacts than the per-gesture bound must not lose any lift.
	current := [10]uint32{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	next := uint32(11)
	for bounce := 0; bounce < 80; bounce++ {
		finger := bounce % 10
		p.feed(End, current[finger], 0, 0)
		p.feed(Begin, next, float64(finger+1)*100, 500)
		current[finger] = next
		next++
	}
	p.wait(800 * ms)
	for _, id := range current {
		p.feed(End, id, 0, 0)
	}
	p.wait(500 * ms)
	if p.r.inProgress || p.r.active != 0 {
		t.Fatalf("gesture must finish when every finger lifts, active=%d", p.r.active)
	}
	got := p.gestures()
	if len(got) != 1 || got[0].Fingers != 10 || got[0].Kind != Hold {
		t.Fatalf("want one 10 finger hold, got %+v", got)
	}
}

func TestBehaviorResetDropsPendingTap(t *testing.T) {
	p := newPlayer(t)
	p.tap(1)
	p.r.Reset()
	p.wait(500 * ms)
	if len(p.gestures()) != 0 {
		t.Fatalf("reset must drop the pending tap, got %+v", p.gestures())
	}
}
