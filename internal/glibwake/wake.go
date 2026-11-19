// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

// Package glibwake lets a Go loop that owns the default GLib main context
// sleep until GLib has work or another goroutine has news for it, instead of
// polling on a short ticker.
package glibwake

/*
#cgo pkg-config: glib-2.0
#include "wait.h"
*/
import "C"

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"
)

var ErrContextBusy = errors.New("GLib main context is owned by another thread")

// Loop must be waited on from the OS thread that owns the GTK/GLib context.
// Wake may be called from any goroutine, including after Close.
type Loop struct {
	read     int
	write    *os.File
	stopWake func() bool
}

// New returns a Loop that also wakes when ctx ends.
func New(ctx context.Context) (*Loop, error) {
	var pipe [2]int
	if err := syscall.Pipe2(pipe[:], syscall.O_NONBLOCK|syscall.O_CLOEXEC); err != nil {
		return nil, err
	}
	// Goroutines blocked on input can outlive the loop. A closed os.File
	// rejects their late writes instead of reaching a reused descriptor.
	loop := &Loop{read: pipe[0], write: os.NewFile(uintptr(pipe[1]), "glib-wake")}
	loop.stopWake = context.AfterFunc(ctx, loop.Wake)
	return loop, nil
}

// Wake ends the current or next Wait. Call it after publishing the news,
// such as after a channel send, so the woken loop can observe it.
func (loop *Loop) Wake() {
	_, _ = loop.write.Write([]byte{0})
}

// Wait dispatches one GLib iteration, sleeping until a source is ready, Wake
// is called, or timeout passes. A negative timeout waits without a limit of
// its own.
func (loop *Loop) Wait(timeout time.Duration) error {
	milliseconds := -1
	if timeout >= 0 {
		milliseconds = int(min((timeout+time.Millisecond-1)/time.Millisecond, 1<<30))
	}
	if C.glibwake_wait(C.int(loop.read), C.int(milliseconds)) != 0 {
		return ErrContextBusy
	}
	return nil
}

func (loop *Loop) Close() {
	loop.stopWake()
	_ = loop.write.Close()
	_ = syscall.Close(loop.read)
}
