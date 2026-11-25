// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package evdev

import (
	"os"
	"testing"
)

// A screen whose raw range is 0..3839 by 0..2399 on a 1920 by 1200 display.
var testDevice = Device{MinX: 0, MaxX: 3839, MinY: 0, MaxY: 2399, Slots: 10}

type frame struct{ events [][3]int32 }

func run(t *testing.T, frames ...frame) []Contact {
	t.Helper()
	tracker := NewTracker(testDevice, 1920, 1200)
	var out []Contact
	for _, f := range frames {
		for _, e := range f.events {
			out = tracker.Event(uint16(e[0]), uint16(e[1]), e[2], out)
		}
		out = tracker.Event(evSyn, synReport, 0, out)
	}
	return out
}

func abs(code, value int32) [3]int32 { return [3]int32{evAbs, code, value} }

func TestBehaviorOneFingerDownMoveUp(t *testing.T) {
	got := run(t,
		frame{[][3]int32{abs(absMTSlot, 0), abs(absMTTrackingID, 7), abs(absMTPositionX, 2000), abs(absMTPositionY, 1000)}},
		frame{[][3]int32{abs(absMTPositionX, 2100)}},
		frame{[][3]int32{abs(absMTTrackingID, -1)}},
	)
	want := []Contact{{Begin, 7, 1000, 500}, {Update, 7, 1050, 500}, {End, 7, 1050, 500}}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("contact %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestBehaviorTwoFingersUseTheirOwnSlots(t *testing.T) {
	got := run(t,
		frame{[][3]int32{abs(absMTSlot, 0), abs(absMTTrackingID, 1), abs(absMTPositionX, 400), abs(absMTPositionY, 400),
			abs(absMTSlot, 1), abs(absMTTrackingID, 2), abs(absMTPositionX, 800), abs(absMTPositionY, 400)}},
		frame{[][3]int32{abs(absMTSlot, 0), abs(absMTTrackingID, -1), abs(absMTSlot, 1), abs(absMTTrackingID, -1)}},
	)
	var begins, ends int
	ids := map[uint32]bool{}
	for _, c := range got {
		ids[c.ID] = true
		switch c.Phase {
		case Begin:
			begins++
		case End:
			ends++
		}
	}
	if begins != 2 || ends != 2 || len(ids) != 2 {
		t.Fatalf("want two separate contacts, got %+v", got)
	}
}

func TestBehaviorReusedSlotEndsTheOldContactFirst(t *testing.T) {
	got := run(t,
		frame{[][3]int32{abs(absMTSlot, 0), abs(absMTTrackingID, 5), abs(absMTPositionX, 100), abs(absMTPositionY, 100)}},
		frame{[][3]int32{abs(absMTTrackingID, 6), abs(absMTPositionX, 300)}},
	)
	if len(got) != 3 || got[1].Phase != End || got[1].ID != 5 || got[2].Phase != Begin || got[2].ID != 6 {
		t.Fatalf("want begin 5, end 5, begin 6, got %+v", got)
	}
}

func TestBehaviorTouchWithinOneFrameIsNotReported(t *testing.T) {
	got := run(t, frame{[][3]int32{abs(absMTTrackingID, 9), abs(absMTPositionX, 10), abs(absMTTrackingID, -1)}})
	if len(got) != 0 {
		t.Fatalf("want nothing, got %+v", got)
	}
}

func TestBehaviorDroppedEventsCancelEveryContact(t *testing.T) {
	tracker := NewTracker(testDevice, 1920, 1200)
	var out []Contact
	for _, e := range [][3]int32{abs(absMTSlot, 0), abs(absMTTrackingID, 1), abs(absMTSlot, 1), abs(absMTTrackingID, 2)} {
		out = tracker.Event(uint16(e[0]), uint16(e[1]), e[2], out)
	}
	out = tracker.Event(evSyn, synReport, 0, out)
	out = tracker.Event(evSyn, synDropped, 0, out[:0])
	if len(out) != 1 || out[0].Phase != Cancel {
		t.Fatalf("want gesture cancelled, got %+v", out)
	}
	out = tracker.Event(evSyn, synReport, 0, out[:0])
	if len(out) != 0 {
		t.Fatalf("nothing may remain after a drop, got %+v", out)
	}
}

func TestBehaviorIoctlNumbersMatchLinux(t *testing.T) {
	if got := ioc(iocWrite, 0x90, 4); got != 0x40044590 {
		t.Fatalf("EVIOCGRAB = %#x", got)
	}
	if got := ioc(iocRead, 0x40+absMTPositionX, 24); got != 0x80184575 {
		t.Fatalf("EVIOCGABS(ABS_MT_POSITION_X) = %#x", got)
	}
}

// Reads the real touch screen's description, without grabbing it.
func TestNativeFindTouchScreens(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_EVDEV") != "1" {
		t.Skip("requires a touch screen and input group access")
	}
	devices, denied := FindTouchScreens()
	t.Logf("devices=%+v denied=%v", devices, denied)
	if len(devices) == 0 {
		t.Fatal("no touch screen found")
	}
}

func TestDroppedFrameIgnoresEventsUntilReport(t *testing.T) {
	tracker := NewTracker(testDevice, 1920, 1200)
	tracker.Event(evSyn, synDropped, 0, nil)
	tracker.Event(evAbs, absMTTrackingID, 42, nil)
	if got := tracker.Event(evSyn, synReport, 0, nil); len(got) != 0 {
		t.Fatalf("incomplete frame emitted %+v", got)
	}
	tracker.Event(evAbs, absMTTrackingID, 43, nil)
	if got := tracker.Event(evSyn, synReport, 0, nil); len(got) != 1 || got[0].ID != 43 {
		t.Fatalf("fresh frame = %+v", got)
	}
}

func TestInvalidSlotDoesNotModifyPreviousFinger(t *testing.T) {
	got := run(t, frame{[][3]int32{abs(absMTTrackingID, 7), abs(absMTPositionX, 200)}},
		frame{[][3]int32{abs(absMTSlot, 100), abs(absMTTrackingID, -1), abs(absMTPositionX, 3000)}})
	if len(got) != 1 || got[0].Phase != Begin {
		t.Fatalf("invalid slot changed valid finger: %+v", got)
	}
}

func TestHighDescriptorFailsWithoutPanic(t *testing.T) {
	screen := &TouchScreen{fd: 100000}
	if _, _, failed := screen.Next(0); !failed {
		t.Fatal("unsupported descriptor must fail")
	}
}
