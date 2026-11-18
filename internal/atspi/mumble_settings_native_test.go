// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestNativeMumbleSettings(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_MUMBLE_SETTINGS") != "1" {
		t.Skip("requires disposable Mumble and private X11/AT-SPI session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	adapter := New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer adapter.Stop(context.Background())
	finished := make(chan struct{})
	go func() {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			if scanner.Text() == "finish" {
				close(finished)
				return
			}
		}
	}()
	fmt.Println("MUMBLE_OBSERVER_READY")
	focusCount, caretCount := 0, 0
	buttons := map[string]bool{}
	for {
		select {
		case event := <-adapter.Events():
			if event.Source.ApplicationProcess != "mumble" {
				continue
			}
			if event.Type == CaretEvent {
				caretCount++
			}
			if event.Type == FocusedStateEvent && event.Detail1 == 1 && !event.ForegroundMismatch {
				focusCount++
				if event.Source.Role == "button" {
					buttons[event.Source.Name] = true
				}
				fmt.Printf("MUMBLE_FOCUS %s %q\n", event.Source.Role, event.Source.Name)
			}
		case <-finished:
			if focusCount < 20 || caretCount == 0 {
				t.Fatalf("insufficient Mumble capture: focus=%d caret=%d", focusCount, caretCount)
			}
			if !buttons["OK"] || !buttons["Cancel"] || !buttons["Apply"] {
				t.Fatalf("dialog button focus missing: OK=%v Cancel=%v Apply=%v", buttons["OK"], buttons["Cancel"], buttons["Apply"])
			}
			t.Logf("Mumble focus captures=%d caret captures=%d", focusCount, caretCount)
			return
		case <-ctx.Done():
			t.Fatal("Mumble settings traversal did not complete")
		}
	}
}
