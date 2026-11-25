// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

// Package evdev reads a touch screen directly from the Linux input layer.
// The device is grabbed with EVIOCGRAB, so while Cthulhu owns it no other
// program, including the X server or a Wayland compositor, sees the touches.
// Reading /dev/input needs membership in the input group or an equivalent
// udev rule. It does not depend on a display server or init system.
package evdev

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	evSyn = 0x00
	evAbs = 0x03

	synReport  = 0
	synDropped = 3

	absMTSlot       = 0x2f
	absMTPositionX  = 0x35
	absMTPositionY  = 0x36
	absMTTrackingID = 0x39
	absMax          = 0x3f

	inputPropDirect = 0x01

	iocRead  = 2
	iocWrite = 1
)

func ioc(dir, nr, size uintptr) uintptr { return dir<<30 | size<<16 | 'E'<<8 | nr }

func ioctl(fd int, request uintptr, arg unsafe.Pointer) error {
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), request, uintptr(arg)); errno != 0 {
		return errno
	}
	return nil
}

type absInfo struct{ Value, Minimum, Maximum, Fuzz, Flat, Resolution int32 }

// Phase values match touch.Begin, touch.Update and touch.End.
const (
	Begin  = 0
	Update = 1
	End    = 2
	Cancel = 3 // Lost events invalidate the whole gesture.
)

// Contact is one finger change in screen pixels.
type Contact struct {
	Phase int
	ID    uint32
	X, Y  float64
}

// Device describes a direct multitouch device such as a touch screen.
type Device struct {
	Path                   string
	Name                   string
	MinX, MaxX, MinY, MaxY int32
	Slots                  int
}

func bitSet(bits []byte, bit int) bool {
	return bit/8 < len(bits) && bits[bit/8]&(1<<(bit%8)) != 0
}

func describe(path string) (Device, bool) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return Device{}, false
	}
	defer file.Close()
	fd := int(file.Fd())
	device := Device{Path: path}
	name := make([]byte, 256)
	if ioctl(fd, ioc(iocRead, 0x06, uintptr(len(name))), unsafe.Pointer(&name[0])) == nil {
		device.Name = strings.TrimRight(string(name), "\x00")
	}
	props := make([]byte, 8)
	if ioctl(fd, ioc(iocRead, 0x09, uintptr(len(props))), unsafe.Pointer(&props[0])) != nil ||
		!bitSet(props, inputPropDirect) {
		return Device{}, false
	}
	abs := make([]byte, absMax/8+1)
	if ioctl(fd, ioc(iocRead, 0x20+evAbs, uintptr(len(abs))), unsafe.Pointer(&abs[0])) != nil ||
		!bitSet(abs, absMTSlot) || !bitSet(abs, absMTPositionX) || !bitSet(abs, absMTPositionY) ||
		!bitSet(abs, absMTTrackingID) {
		return Device{}, false
	}
	read := func(code uintptr) (absInfo, bool) {
		var info absInfo
		err := ioctl(fd, ioc(iocRead, 0x40+code, unsafe.Sizeof(info)), unsafe.Pointer(&info))
		return info, err == nil
	}
	x, okX := read(absMTPositionX)
	y, okY := read(absMTPositionY)
	slots, okSlots := read(absMTSlot)
	if !okX || !okY || !okSlots || x.Maximum <= x.Minimum || y.Maximum <= y.Minimum {
		return Device{}, false
	}
	device.MinX, device.MaxX, device.MinY, device.MaxY = x.Minimum, x.Maximum, y.Minimum, y.Maximum
	device.Slots = int(slots.Maximum) + 1
	return device, true
}

// FindTouchScreens lists direct multitouch devices. Unreadable devices are
// skipped; denied reports whether any device could not be opened, which
// usually means the user is not in the input group.
func FindTouchScreens() (devices []Device, denied bool) {
	paths, _ := filepath.Glob("/dev/input/event*")
	sort.Strings(paths)
	for _, path := range paths {
		if file, err := os.Open(path); err != nil {
			if errors.Is(err, os.ErrPermission) {
				denied = true
			}
			continue
		} else {
			file.Close()
		}
		if device, ok := describe(path); ok {
			devices = append(devices, device)
		}
	}
	return devices, denied
}

// TouchScreen owns one grabbed touch device. Use it from one goroutine.
type TouchScreen struct {
	Device  Device
	file    *os.File
	fd      int
	tracker *Tracker
	buffer  []byte
	pending []Contact
}

// Open opens and grabs a touch screen, mapping it onto a screen of the given
// size in pixels.
func Open(device Device, screenWidth, screenHeight int) (*TouchScreen, error) {
	file, err := os.OpenFile(device.Path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	fd := int(file.Fd())
	if _, _, err := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), ioc(iocWrite, 0x90, 4), 1); err != 0 {
		file.Close()
		return nil, fmt.Errorf("grab %s: %w", device.Path, err)
	}
	return &TouchScreen{Device: device, file: file, fd: fd,
		tracker: NewTracker(device, screenWidth, screenHeight), buffer: make([]byte, inputEventSize*64)}, nil
}

const inputEventSize = int(unsafe.Sizeof(syscall.Timeval{})) + 8

// Next waits up to timeout for one contact change. failed reports that the
// device went away, for example when it was unplugged.
func (screen *TouchScreen) Next(timeout time.Duration) (contact Contact, ok, failed bool) {
	if len(screen.pending) > 0 {
		contact, screen.pending = screen.pending[0], screen.pending[1:]
		return contact, true, false
	}
	var set syscall.FdSet
	bits := int(unsafe.Sizeof(set.Bits[0])) * 8
	if screen.fd < 0 || screen.fd >= len(set.Bits)*bits {
		return Contact{}, false, true
	}
	set.Bits[screen.fd/bits] |= 1 << (uint(screen.fd) % uint(bits))
	tv := syscall.NsecToTimeval(timeout.Nanoseconds())
	n, err := syscall.Select(screen.fd+1, &set, nil, nil, &tv)
	if err != nil {
		if errors.Is(err, syscall.EINTR) {
			return Contact{}, false, false
		}
		return Contact{}, false, true
	}
	if n <= 0 {
		return Contact{}, false, false
	}
	count, err := syscall.Read(screen.fd, screen.buffer)
	if err != nil {
		if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EINTR) {
			return Contact{}, false, false
		}
		return Contact{}, false, true
	}
	if count == 0 {
		return Contact{}, false, true
	}
	for offset := 0; offset+inputEventSize <= count; offset += inputEventSize {
		record := screen.buffer[offset+inputEventSize-8 : offset+inputEventSize]
		screen.pending = screen.tracker.Event(binary.NativeEndian.Uint16(record),
			binary.NativeEndian.Uint16(record[2:]), int32(binary.NativeEndian.Uint32(record[4:])), screen.pending)
	}
	for _, event := range screen.pending {
		if event.Phase == Cancel {
			// Reopen after overflow to discard unknown kernel slot state.
			screen.pending = nil
			return Contact{}, false, true
		}
	}
	if len(screen.pending) == 0 {
		return Contact{}, false, false
	}
	contact, screen.pending = screen.pending[0], screen.pending[1:]
	return contact, true, false
}

// Close releases the grab so other programs see touches again.
func (screen *TouchScreen) Close() {
	if screen == nil || screen.file == nil {
		return
	}
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, uintptr(screen.fd), ioc(iocWrite, 0x90, 4), 0)
	screen.file.Close()
	screen.file = nil
}

// Tracker turns multitouch protocol B events into contact changes. It is
// separate from the device so it can be tested without hardware.
type Tracker struct {
	device        Device
	width, height float64
	slot          int
	dropped       bool
	slots         []slotState
}

type slotState struct {
	active, began, moved, ended, replaced bool
	id, oldID                             uint32
	x, y                                  int32
}

func NewTracker(device Device, screenWidth, screenHeight int) *Tracker {
	slots := device.Slots
	if slots <= 0 || slots > 64 {
		slots = 64
	}
	return &Tracker{device: device, width: float64(screenWidth), height: float64(screenHeight),
		slots: make([]slotState, slots)}
}

func (tracker *Tracker) screen(x, y int32) (float64, float64) {
	d := tracker.device
	sx := float64(x-d.MinX) * tracker.width / float64(d.MaxX-d.MinX+1)
	sy := float64(y-d.MinY) * tracker.height / float64(d.MaxY-d.MinY+1)
	return sx, sy
}

// Event handles one input event and appends finished contact changes, which
// are only emitted at SYN_REPORT so each frame is consistent.
func (tracker *Tracker) Event(kind, code uint16, value int32, out []Contact) []Contact {
	if tracker.dropped {
		if kind == evSyn && code == synReport {
			tracker.dropped = false
		}
		return out
	}
	switch kind {
	case evAbs:
		if code == absMTSlot {
			tracker.slot = int(value)
			return out
		}
		if tracker.slot < 0 || tracker.slot >= len(tracker.slots) {
			return out
		}
		state := &tracker.slots[tracker.slot]
		switch code {
		case absMTTrackingID:
			if value >= 0 {
				// A new contact in a slot that still holds one ends the old one.
				if state.active {
					state.replaced, state.oldID, state.ended = true, state.id, false
				}
				state.began, state.id = true, uint32(value)
			} else if state.began {
				// Landed and lifted within one frame: never report it.
				state.began = false
			} else if state.active {
				state.ended = true
			}
		case absMTPositionX:
			state.x, state.moved = value, true
		case absMTPositionY:
			state.y, state.moved = value, true
		}
	case evSyn:
		switch code {
		case synReport:
			out = tracker.flush(out)
		case synDropped:
			// Never turn incomplete input into taps or activation.
			clear(tracker.slots)
			tracker.slot, tracker.dropped = 0, true
			out = append(out, Contact{Phase: Cancel})
		}
	}
	return out
}

func (tracker *Tracker) flush(out []Contact) []Contact {
	for index := range tracker.slots {
		state := &tracker.slots[index]
		x, y := tracker.screen(state.x, state.y)
		if state.replaced {
			out = append(out, Contact{Phase: End, ID: state.oldID, X: x, Y: y})
			state.active, state.replaced = false, false
		}
		if state.began {
			out = append(out, Contact{Phase: Begin, ID: state.id, X: x, Y: y})
			state.active, state.began, state.moved = true, false, false
		}
		if state.moved && state.active {
			out = append(out, Contact{Phase: Update, ID: state.id, X: x, Y: y})
		}
		state.moved = false
		if state.ended && state.active {
			out = append(out, Contact{Phase: End, ID: state.id, X: x, Y: y})
			state.active = false
		}
		state.ended = false
	}
	return out
}
