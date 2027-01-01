// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

func mirroredCaretCursor(t *testing.T, text caretTextReader, multiple bool) *DocumentCursor {
	t.Helper()
	var nodes []atspi.TreeNode
	for _, path := range []string{"/doc", "/paragraph", "/text", "/other"} {
		snapshot := atspi.Snapshot{BusName: webID(path).BusName, Path: path, Role: "static", CharacterCount: utf8.RuneCountInString(text[webID(path)])}
		node := atspi.TreeNode{Snapshot: snapshot}
		if path == "/doc" {
			node.Snapshot.Role = "document web"
			node.Children = []atspi.ObjectID{webID("/paragraph")}
		}
		if path == "/paragraph" {
			node.Snapshot.Role = "paragraph"
			node.Children = []atspi.ObjectID{webID("/text")}
			if multiple {
				node.Children = append(node.Children, webID("/other"))
			}
		}
		if path == "/other" && !multiple {
			continue
		}
		nodes = append(nodes, node)
	}
	tree, err := atspi.NewAccessibleTree(webID("/doc"), nodes)
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := NewDocumentCursor(tree)
	if err != nil {
		t.Fatal(err)
	}
	return cursor
}

func TestNativeCaretSelectionEndpointTransfersToTextChild(t *testing.T) {
	text := caretTextReader{webID("/paragraph"): "When autocomplete", webID("/text"): "When autocomplete"}
	cursor := mirroredCaretCursor(t, text, false)
	for _, offset := range []int{6, 11, 17, 9, 0} {
		if err := cursor.syncNativeCaret(context.Background(), text, webID("/paragraph"), offset); err != nil {
			t.Fatal(err)
		}
		move, err := cursor.MoveCaret(context.Background(), text, CaretPreviousCharacter)
		if err != nil {
			t.Fatal(err)
		}
		if offset > 0 && (move.Position.Object.ID() != webID("/text") || move.Position.Offset != offset-1) {
			t.Fatalf("offset %d: move = %+v", offset, move)
		}
	}
}

func TestNativeCaretRejectsAmbiguousOffsetDomains(t *testing.T) {
	for _, test := range []struct {
		name, child string
		multiple    bool
		offset      int
	}{
		{"different text same count", "other", false, 2},
		{"different count", "shorter", false, 2},
		{"embedded text", "hello", false, 2},
		{"multiple children", "hello", true, 2},
		{"invalid offset", "hello", false, 6},
	} {
		t.Run(test.name, func(t *testing.T) {
			parent := "hello"
			if test.name == "embedded text" {
				parent = "\ufffc"
			}
			text := caretTextReader{webID("/paragraph"): parent, webID("/text"): test.child}
			cursor := mirroredCaretCursor(t, text, test.multiple)
			if err := cursor.syncNativeCaret(context.Background(), text, webID("/paragraph"), test.offset); !errors.Is(err, atspi.ErrNoDocumentCaret) {
				t.Fatalf("sync = %v", err)
			}
		})
	}
}

type expandedCaretReader map[atspi.ObjectID]atspi.DocumentCaretText

func (reader expandedCaretReader) ReadDocumentCaret(_ context.Context, object atspi.ObjectReference, _ int, _ atspi.DocumentCaretUnit) (atspi.DocumentCaretText, error) {
	return reader[object.ID()], nil
}

func TestNativeCaretRejectsMatchingExpandedTextWithDifferentNativeOffsets(t *testing.T) {
	cursor := mirroredCaretCursor(t, caretTextReader{webID("/paragraph"): "\ufffcxy", webID("/text"): "axy"}, false)
	reader := expandedCaretReader{
		webID("/paragraph"): {Start: 0, End: 3, RawText: "\ufffcxy", Text: "axy", Expanded: true},
		webID("/text"):      {Start: 0, End: 3, RawText: "axy", Text: "axy"},
	}
	if err := cursor.syncNativeCaret(context.Background(), reader, webID("/paragraph"), 1); !errors.Is(err, atspi.ErrNoDocumentCaret) {
		t.Fatalf("expanded display text authorized native offset transfer: %v", err)
	}
}

func TestWorkerNativeCaretHandoffPrecedesNextArrow(t *testing.T) {
	text := caretTextReader{webID("/text"): "When autocomplete"}
	navigator := &boundaryNavigator{fakeCapturer: &fakeCapturer{}, caretTextReader: text}
	worker, err := NewWorker(navigator, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	worker.SyncFocus(webID("/text"))
	cursor := newCaretTextCursor(t, text)
	syncResult, cursor := worker.syncDocumentCaret(context.Background(), cursor, request{nativeCaretFocus: webID("/text"), nativeCaretOffset: 11})
	if syncResult.Err != nil || syncResult.DocumentPosition.Offset != 11 {
		t.Fatalf("handoff = %+v", syncResult)
	}
	result, _ := worker.moveDocumentCaret(context.Background(), cursor, CaretNextCharacter, 0)
	if result.Err != nil || result.DocumentPosition.Offset != 12 || result.DocumentCaretText != "p" || navigator.offset != 12 {
		t.Fatalf("move after selection = %+v; native offset = %d", result, navigator.offset)
	}
	worker.SyncFocus(webID("/next"))
	stale, _ := worker.syncDocumentCaret(context.Background(), cursor, request{nativeCaretFocus: webID("/text"), nativeCaretOffset: 2})
	if !errors.Is(stale.Err, atspi.ErrStaleObject) {
		t.Fatalf("stale sync = %+v", stale)
	}
}

// A loading page can report the same caret many times while the worker is
// still capturing. The jump to the address's fragment follows them.
func TestNativeCaretBurstLeavesRoomForFragment(t *testing.T) {
	text := caretTextReader{webID("/a"): "Alpha"}
	capturer := newTurnoverCapturer(text)
	capturer.set(webID("/a"), caretDocument(t, "/doc", text, "/a"), nil)
	capturer.block = make(chan struct{})
	worker, cancel := clockedWorker(t, capturer, &inputClock{})
	defer cancel()
	worker.SyncFocus(webID("/a"))
	for offset := range 4 * requestCapacity {
		if err := worker.SyncDocumentCaret(webID("/a"), offset%5); err != nil {
			t.Fatalf("caret %d: %v", offset, err)
		}
		if offset == 0 {
			<-capturer.captured
		}
	}
	if err := worker.SyncDocumentCaret(webID("/a"), 3); err != nil {
		t.Fatal(err)
	}
	if err := worker.JumpToDocumentFragment("post"); err != nil {
		t.Fatalf("fragment after a caret burst: %v", err)
	}
	close(capturer.block)
	first, newest, fragment := waitResult(t, worker), waitResult(t, worker), waitResult(t, worker)
	if first.Err != nil || !first.DocumentNativeCaret || first.DocumentPosition.Offset != 0 {
		t.Fatalf("caret already being read = %+v", first)
	}
	if newest.Err != nil || !newest.DocumentNativeCaret || newest.DocumentPosition.Offset != 3 {
		t.Fatalf("newest caret = %+v", newest)
	}
	if !fragment.DocumentFragment {
		t.Fatalf("result after the carets = %+v", fragment)
	}
}

// A command queued between two carets starts from the first of them.
func TestNativeCaretStaysBehindEarlierCommand(t *testing.T) {
	worker, err := NewWorker(&fakeCapturer{}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	queue := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	queue(worker.SyncDocumentCaret(webID("/a"), 1))
	queue(worker.MoveDocumentCaret(CaretNextCharacter))
	queue(worker.SyncDocumentCaret(webID("/a"), 4))
	queue(worker.SyncDocumentCaret(webID("/b"), 5))
	queue(worker.ReadCurrentLine(true, FlatSpeak))
	queue(worker.SyncDocumentCaret(webID("/b"), 6))
	var got []string
	for range len(worker.requests) {
		next := <-worker.requests
		worker.takeNativeCaret(&next)
		switch {
		case next.nativeCaret:
			got = append(got, fmt.Sprintf("%s:%d", next.nativeCaretFocus.Path, next.nativeCaretOffset))
		case next.currentLine:
			got = append(got, "line")
		default:
			got = append(got, "move")
		}
	}
	want := []string{webID("/a").Path + ":1", "move", webID("/b").Path + ":5", "line", webID("/b").Path + ":6"}
	if !slices.Equal(got, want) {
		t.Fatalf("queue = %v, want %v", got, want)
	}
	// Once taken, a position is no longer replaced.
	queue(worker.SyncDocumentCaret(webID("/b"), 7))
	if len(worker.requests) != 1 {
		t.Fatalf("caret after an empty queue left %d requests", len(worker.requests))
	}
}

// Reading the page for a caret is worth its full budget, because later
// commands need the same capture. It ends at once when the page is replaced.
func TestNativeCaretCaptureLastsUntilDocumentReset(t *testing.T) {
	text := caretTextReader{webID("/a"): "Alpha"}
	capturer := newTurnoverCapturer(text)
	capturer.set(webID("/a"), caretDocument(t, "/doc", text, "/a"), nil)
	capturer.block = make(chan struct{})
	worker, err := NewWorker(capturer, 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.SetDocumentCaptureTimeout(10 * time.Second); err != nil {
		t.Fatal(err)
	}
	if err := worker.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	worker.SyncFocus(webID("/a"))
	if err := worker.SyncDocumentCaret(webID("/a"), 2); err != nil {
		t.Fatal(err)
	}
	<-capturer.captured
	select {
	case err := <-capturer.blockedErr:
		t.Fatalf("capture ended with the short native deadline: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	worker.ResetDocument(webID("/doc"), webID("/a"))
	select {
	case err := <-capturer.blockedErr:
		// A deadline would mark the browser as not responding.
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("replaced page ended the capture with %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("caret capture outlived its page")
	}
}
