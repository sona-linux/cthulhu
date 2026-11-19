// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package glibwake

import (
	"context"
	"runtime"
	"testing"
	"time"
)

func TestWaitEndsOnWakeTimeoutAndCancellation(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	loop, err := New(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()

	start := time.Now()
	if err := loop.Wait(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 15*time.Millisecond {
		t.Fatalf("timeout ended after %v", elapsed)
	}

	go func() {
		time.Sleep(10 * time.Millisecond)
		loop.Wake()
	}()
	if err := waitWithin(t, loop, 5*time.Second); err != nil {
		t.Fatal(err)
	}

	// Earlier wakes are consumed, so an idle wait now blocks until cancel.
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()
	if err := waitWithin(t, loop, 5*time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestWakeAfterCloseIsHarmless(t *testing.T) {
	loop, err := New(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	loop.Close()
	loop.Wake()
}

// waitWithin waits without a timeout of its own and fails if nothing woke it.
func waitWithin(t *testing.T, loop *Loop, limit time.Duration) error {
	t.Helper()
	guard := time.AfterFunc(limit, loop.Wake)
	defer guard.Stop()
	start := time.Now()
	err := loop.Wait(-1)
	if time.Since(start) >= limit {
		t.Fatal("wait was not woken")
	}
	return err
}
