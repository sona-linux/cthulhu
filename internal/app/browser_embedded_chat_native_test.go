// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/review"
)

func TestNativeBrowserEmbeddedChat(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" && os.Getenv("CTHULHU_NATIVE_FIREFOX") != "1" {
		t.Skip("requires private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	adapter := atspi.New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer adapter.Stop(context.Background())
	var focus atspi.ObjectID
	for range 25 {
		if out, err := exec.CommandContext(ctx, "xdotool", "key", "--clearmodifiers", "Tab").CombinedOutput(); err != nil {
			t.Fatalf("fixture focus: %v %s", err, out)
		}
		delay := time.NewTimer(150 * time.Millisecond)
	waitFocus:
		for {
			select {
			case event := <-adapter.Events():
				if isFocusGainEvent(event) && event.Source.Name == "Before chat" {
					focus = event.Source.ID()
					break waitFocus
				}
			case <-delay.C:
				break waitFocus
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		delay.Stop()
		if focus.Valid() {
			break
		}
	}
	if !focus.Valid() {
		t.Fatal("fixture's first button never received focus")
	}

	worker, err := review.NewWorker(adapter, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer worker.Stop(context.Background())
	worker.SyncFocus(focus)
	keys := &modeKeys{}
	browser := newBrowserModeController(nil, keys, nil)
	handler := accessibilityEventHandler{state: &eventLoopState{}, browser: browser, objectReview: worker,
		logger: slog.New(slog.DiscardHandler)}
	read := func(want string) review.Result {
		t.Helper()
		select {
		case result := <-worker.Results():
			if result.Err != nil || !result.Moved || discussionLineText(result) != want {
				t.Fatalf("line = %q, want %q: moved=%t err=%v", discussionLineText(result), want, result.Moved, result.Err)
			}
			browser.navigated(result.DocumentPosition, result.DocumentFocus, result.DocumentCaretContext...)
			return result
		case <-ctx.Done():
			t.Fatal(ctx.Err())
			return review.Result{}
		}
	}
	move := func(command review.DocumentCaretCommand, want string) review.Result {
		t.Helper()
		if err := worker.MoveDocumentCaret(command); err != nil {
			t.Fatal(err)
		}
		return read(want)
	}
	if err := worker.MoveDocument(review.DocumentHeading, 2, false); err != nil {
		t.Fatal(err)
	}
	read("Chat messages")
	first := move(review.CaretNextLine, "First chat message.")

	// Replay the frame focus reported during the original failure using the
	// browser's real document ancestry. Timing of native echoes varies with
	// the provider; deliver one between each pair of browse commands.
	top := first.DocumentPosition.Document.ID()
	var frame atspi.Snapshot
	for index, ancestor := range first.DocumentCaretContext {
		if atspi.IsWebDocumentRole(ancestor.Role) && ancestor.ID() != top {
			frame = ancestor
			frame.BrailleContext = first.DocumentCaretContext[index+1:]
			break
		}
	}
	if !frame.ID().Valid() {
		t.Fatal("message was not inside an embedded document")
	}
	frameFocus := atspi.NewEvent(atspi.FocusedStateEvent, frame)
	frameFocus.Detail1 = 1
	for _, step := range []struct {
		command review.DocumentCaretCommand
		want    string
	}{
		{review.CaretNextLine, "Second chat message."},
		{review.CaretNextLine, "Third chat message."},
		{review.CaretPreviousLine, "Second chat message."},
		{review.CaretPreviousLine, "First chat message."},
	} {
		if !handler.filterNavigationAndNames(frameFocus, input.Activity{}, input.LineIntent) || !keys.enabled {
			t.Fatal("frame focus displaced the virtual chat position")
		}
		move(step.command, step.want)
	}
}
