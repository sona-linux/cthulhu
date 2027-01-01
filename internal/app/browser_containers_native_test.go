// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/review"
)

func TestNativeBrowserContainersAndWindow(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" {
		t.Skip("requires private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	fixture := startDiscussionFixture(t, ctx)
	fixture.line(fixture.caret(review.CaretDocumentStart), "document start", "Discussion start")
	if result := fixture.caret(review.CaretContainerEnd); !errors.Is(result.Err, review.ErrNotInContainer) {
		t.Fatalf("outside every container: %+v", result.Err)
	}
	fixture.down("Start of page text with a plain link inside.")
	fixture.down("• Item one")
	fixture.down("• Item two")
	fixture.line(fixture.caret(review.CaretContainerStart), "container start", "• Item one")
	fixture.line(fixture.caret(review.CaretContainerEnd), "container end", "After the list.")
	fixture.up("• Item two")
	// Jumping to a list by its own key stands on the list itself.
	fixture.caret(review.CaretDocumentStart)
	if result := fixture.move(review.DocumentList, 0, false); result.Err != nil || !result.Moved {
		t.Fatalf("list: %+v", result.Err)
	}
	fixture.line(fixture.caret(review.CaretContainerEnd), "end of the list", "After the list.")

	window, err := fixture.worker.ReadWindow(ctx)
	if err != nil || !strings.Contains(window.Title, "Cthulhu Browser Probe") || !slices.ContainsFunc(window.Lines, func(line string) bool {
		return strings.Contains(line, "Start of page text with")
	}) {
		t.Fatalf("window = %q %q, %v", window.Title, window.Lines, err)
	}
	if strings.Contains(strings.Join(window.Lines, " "), "hidden") {
		t.Fatal("window reading exposed a password")
	}
	if status, err := fixture.worker.ReadStatusBar(ctx); !errors.Is(err, review.ErrNoStatusBar) {
		t.Fatalf("page status region read as a status bar: %q, %v", status.Lines, err)
	}
}
