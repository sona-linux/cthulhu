// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package braille

import (
	"context"
	"io"
	"testing"
	"time"
)

func TestRunVirtualCancelUnblocksIdleInput(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- RunVirtual(ctx, reader, io.Discard) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("cancelled RunVirtual: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunVirtual did not return after cancellation on blocked input")
	}
}
