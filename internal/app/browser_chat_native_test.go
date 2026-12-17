// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/review"
)

// TestNativeBrowserChatTurnRebuild uses tests/browser-chat.html. Chat clients
// rebuild their latest exchange as new nodes while the reader sits in it.
// Line navigation must continue inside the rebuilt turn rather than restart
// at the top of the thread or report a lost position, and inline code must
// stay part of its sentence.
func TestNativeBrowserChatTurnRebuild(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" {
		t.Skip("requires private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	adapter := atspi.New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer adapter.Stop(context.Background())
	// The fixture focuses its latest turn heading every second.
	var focus atspi.ObjectID
	deadline := time.After(10 * time.Second)
	for !focus.Valid() {
		select {
		case event := <-adapter.Events():
			if isFocusEvent(event.Type) && event.Source.Role == "heading" && event.Source.Name == "Assistant said:" {
				focus = event.Source.ID()
			}
		case <-deadline:
			t.Fatal("chat fixture never focused its latest heading")
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	tree, err := adapter.CaptureDocument(ctx, focus)
	if err != nil {
		t.Fatal(err)
	}
	root, err := tree.Root()
	if err != nil {
		t.Fatal(err)
	}
	document := root.ID()
	go func() {
		for {
			select {
			case <-adapter.Events():
			case <-ctx.Done():
				return
			}
		}
	}()
	worker, err := review.NewWorker(adapter, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer worker.Stop(context.Background())
	worker.SyncFocus(document)
	line := func(label string) string {
		t.Helper()
		select {
		case result := <-worker.Results():
			if result.Err != nil || !result.Moved {
				t.Fatalf("%s: moved=%v err=%v diagnostics=%+v", label, result.Moved, result.Err, result.DocumentDiagnostics)
			}
			text := result.DocumentCaretText
			if result.DocumentCaretLine != nil {
				parts := make([]string, 0, len(result.DocumentCaretLine.Contents))
				for _, content := range result.DocumentCaretLine.Contents {
					parts = append(parts, content.Text)
				}
				text = strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
			}
			if text == "" {
				text = result.DocumentPosition.Snapshot.Name
			}
			return text
		case <-ctx.Done():
			t.Fatal(ctx.Err())
			return ""
		}
	}
	heading := func() string {
		t.Helper()
		if err := worker.MoveDocument(review.DocumentHeading, 6, false); err != nil {
			t.Fatal(err)
		}
		return line("next level 6 heading")
	}
	down := func() string {
		t.Helper()
		if err := worker.MoveDocumentCaret(review.CaretNextLine); err != nil {
			t.Fatal(err)
		}
		return line("next line")
	}
	if got := heading(); got != "Assistant said:" {
		t.Fatalf("first answer heading = %q", got)
	}
	for _, want := range []string{"The good news is that you probably do not need new keys.", "Current state",
		"Run sample-tool --version to check the installed version of the client."} {
		if got := down(); got != want {
			t.Fatalf("answer line = %q, want %q", got, want)
		}
	}
	// The latest exchange is rebuilt every second. Let at least one rebuild
	// retire the heading under the cursor before each Down.
	for round := range 3 {
		if got := heading(); got != "Assistant said:" {
			t.Fatalf("round %d: latest answer heading = %q", round, got)
		}
		time.Sleep(1200 * time.Millisecond)
		if got := down(); got != "Thought for a few seconds" {
			t.Fatalf("round %d: line after rebuilt heading = %q, want the rebuilt turn's first line", round, got)
		}
		if got := down(); got != "Not necessarily. Older keys are still fine for most uses." {
			t.Fatalf("round %d: second line in rebuilt turn = %q", round, got)
		}
		// Return to the top so the next level 6 search reaches the latest turn.
		if err := worker.MoveDocumentCaret(review.CaretDocumentStart); err != nil {
			t.Fatal(err)
		}
		line("document start")
		if got := heading(); got != "Assistant said:" {
			t.Fatalf("round %d: first answer heading = %q", round, got)
		}
	}
}
