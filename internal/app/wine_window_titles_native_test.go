// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/wine"
)

type wineTitleLoopAdapter struct {
	fakeAdapter
	*reviewFocusMonitor
}

func TestPrivateWineTitleSurvivesReviewFocusBurst(t *testing.T) {
	if os.Getenv("CTHULHU_WINE_TITLE_DBUS") != "1" {
		t.Skip("requires a private D-Bus session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	logger := slog.New(slog.DiscardHandler)
	registry := wine.NewReviewRegistry(logger)
	if err := registry.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer registry.Stop(context.Background())
	_, fixture, monitor, worker := reviewFocusSetup(t)
	notice := fixture.notices[0]
	if !registry.RegisterProvider(notice.Sender, wine.ReviewObjectPath, wine.ReviewProtocolVersion) ||
		!registry.PresentFocus(notice.Sender, notice) {
		t.Fatal("could not register private Wine focus")
	}
	adapter := &wineTitleLoopAdapter{fakeAdapter: fakeAdapter{events: make(chan atspi.Event)}, reviewFocusMonitor: monitor}
	live := &liveSettings{wineReview: registry}
	settings := config.DefaultSettings()
	settings.Reading.AutomaticallyReadTitleChanges = false
	live.Store(settings)
	queue := &fakeSpeechQueue{spoken: make(chan string, 8), requests: make(chan speechRequest, 8)}
	done := make(chan error, 1)
	go func() {
		done <- processEventsWithInput(ctx, logger, queue, adapter, nil, worker, 0, live, nil, nil, nil)
	}()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	for worker.Focus() != notice.ID() {
		select {
		case <-ctx.Done():
			t.Fatal("Wine review did not establish focus")
		case <-time.After(time.Millisecond):
		}
	}
	// Wine publishes the frame, then its focused edit control while the
	// native title introduction is waiting. Both belong to the same window.
	notice.Focus = "edit"
	notice.Revision++
	if !registry.PresentFocus(notice.Sender, notice) {
		t.Fatal("could not publish focused edit control")
	}
	select {
	case request := <-queue.requests:
		if request.Text != "Same title" || request.Cause != "window-title" || !request.Append {
			t.Fatalf("Wine window introduction = %+v", request)
		}
	case <-time.After(time.Second):
		t.Fatal("Wine review focus burst cancelled the title introduction")
	}
	notice.Revision++
	registry.PresentFocus(notice.Sender, notice)
	select {
	case request := <-queue.requests:
		t.Fatalf("Wine control revision repeated the title: %+v", request)
	case <-time.After(300 * time.Millisecond):
	}
}
