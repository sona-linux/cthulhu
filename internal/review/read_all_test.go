// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

type readAllCapturer struct {
	*fakeCapturer
	caretTextReader
	tree             *atspi.AccessibleTree
	nativePlacements int
}

func (capturer *readAllCapturer) CaptureDocument(ctx context.Context, _ atspi.ObjectID) (*atspi.AccessibleTree, error) {
	return capturer.tree, ctx.Err()
}

type sequenceReadAllCapturer struct {
	*fakeCapturer
	caretTextReader
	trees           []*atspi.AccessibleTree
	index           int
	invalidateTree  *atspi.AccessibleTree
	staleOnce       bool
	staleAt         int
	reads           int
	invalidateAfter bool
}

func (capturer *sequenceReadAllCapturer) CaptureDocument(context.Context, atspi.ObjectID) (*atspi.AccessibleTree, error) {
	if capturer.index >= len(capturer.trees) {
		return nil, errors.New("no more trees")
	}
	tree := capturer.trees[capturer.index]
	capturer.index++
	return tree, nil
}

func (capturer *sequenceReadAllCapturer) ReadDocumentCaret(ctx context.Context, reference atspi.ObjectReference, offset int, unit atspi.DocumentCaretUnit) (atspi.DocumentCaretText, error) {
	capturer.reads++
	if capturer.staleOnce || capturer.staleAt == capturer.reads {
		capturer.staleOnce = false
		capturer.invalidateTree.InvalidateSnapshot(reference.ID())
		return atspi.DocumentCaretText{}, atspi.ErrStaleSnapshot
	}
	result, err := capturer.caretTextReader.ReadDocumentCaret(ctx, reference, offset, unit)
	if capturer.invalidateAfter {
		capturer.invalidateAfter = false
		capturer.invalidateTree.InvalidateSnapshot(reference.ID())
	}
	return result, err
}

func TestReadAllProgressRebindsEarlierLineAfterRecapture(t *testing.T) {
	text := caretTextReader{webID("/text"): "First\nSecond\n", webID("/next"): "Last"}
	cursor := newCaretTextCursor(t, text)
	fresh := newCaretTextCursor(t, text).tree
	// Give the recaptured text a new generation, as happens when a provider
	// removes and recreates the object while keeping its accessible path.
	fresh.Invalidate(webID("/text"))
	nodes := make([]atspi.TreeNode, 0, 3)
	for _, path := range []string{"/doc", "/text", "/next"} {
		snapshot := atspi.NewSnapshot(path, "", "static", "", "")
		snapshot.BusName = webID(path).BusName
		snapshot.CharacterCount = len([]rune(text[webID(path)]))
		node := atspi.TreeNode{Snapshot: snapshot}
		if path == "/doc" {
			node.Snapshot.Role = "document web"
			node.Children = []atspi.ObjectID{webID("/text"), webID("/next")}
		}
		nodes = append(nodes, node)
	}
	if err := fresh.Replace(webID("/doc"), nodes); err != nil {
		t.Fatal(err)
	}
	capturer := &sequenceReadAllCapturer{
		caretTextReader: text, trees: []*atspi.AccessibleTree{fresh},
		invalidateTree: cursor.tree, staleAt: 2,
	}
	worker, _ := NewWorker(capturer, time.Second)
	worker.SyncFocus(webID("/text"))
	result := worker.readEntireAll(context.Background(), cursor)
	if result.Err != nil || len(result.ReadAllLines) < 2 {
		t.Fatalf("read all after recapture: %+v", result)
	}
	result.ReadAllProgress(0)
	request := <-worker.requests
	if request.readTree != fresh {
		t.Fatal("progress did not use recaptured tree")
	}
	followedCursor, followed := worker.followReadAll(context.Background(), cursor, request)
	if !followed || followedCursor.places[len(followedCursor.places)-1].object != request.readPosition.Object {
		t.Fatalf("first spoken line did not move the browse cursor after recapture: %+v", request.readPosition)
	}
	current, err := fresh.Reference(webID("/text"))
	if err != nil || request.readPosition.Object != current {
		t.Fatalf("spoken line did not rebind to the current object: %v, %v", request.readPosition.Object, err)
	}
}

func TestReadAllRetriesSecondStaleSnapshotCapture(t *testing.T) {
	text := caretTextReader{webID("/text"): "First\nSecond\n", webID("/next"): "Last"}
	stale := newCaretTextCursor(t, text).tree
	stale.InvalidateSnapshot(webID("/text"))
	fresh := newCaretTextCursor(t, text).tree
	capturer := &sequenceReadAllCapturer{caretTextReader: text, trees: []*atspi.AccessibleTree{stale, fresh}}
	worker, _ := NewWorker(capturer, time.Second)
	worker.SyncFocus(webID("/text"))
	cursor := newCaretTextCursor(t, text)
	cursor.tree.InvalidateSnapshot(webID("/text"))
	result := worker.readEntireAll(context.Background(), cursor)
	if result.Err != nil || len(result.ReadAllLines) == 0 {
		t.Fatalf("read all after stale snapshot retry: %+v", result)
	}
}

func TestReadAllRetriesStaleLineMovementWithoutSkipping(t *testing.T) {
	text := caretTextReader{webID("/text"): "First\nSecond\n", webID("/next"): "Last"}
	cursor := newCaretTextCursor(t, text)
	fresh := newCaretTextCursor(t, text).tree
	secondFresh := newCaretTextCursor(t, text).tree
	thirdFresh := newCaretTextCursor(t, text).tree
	fourthFresh := newCaretTextCursor(t, text).tree
	capturer := &sequenceReadAllCapturer{
		caretTextReader: text,
		trees:           []*atspi.AccessibleTree{fresh, secondFresh, thirdFresh, fourthFresh},
		invalidateTree:  cursor.tree,
		staleOnce:       true,
	}
	worker, _ := NewWorker(capturer, time.Second)
	worker.SyncFocus(webID("/text"))
	result := worker.readEntireAll(context.Background(), cursor)
	if result.Err != nil || len(result.ReadAllLines) < 2 {
		t.Fatalf("read all stale line movement retry: %+v", result)
	}
}

func TestReadAllContinuesWhenAncestorContextBecomesStale(t *testing.T) {
	text := caretTextReader{webID("/text"): "First\nSecond\n", webID("/next"): "Last"}
	cursor := newCaretTextCursor(t, text)
	fresh := newCaretTextCursor(t, text).tree
	capturer := &sequenceReadAllCapturer{
		caretTextReader: text,
		trees:           []*atspi.AccessibleTree{fresh, fresh},
		invalidateTree:  cursor.tree,
		invalidateAfter: true,
	}
	worker, _ := NewWorker(capturer, time.Second)
	worker.SyncFocus(webID("/text"))
	result := worker.readEntireAll(context.Background(), cursor)
	if result.Err != nil || len(result.ReadAllLines) < 2 {
		t.Fatalf("read all stale ancestor context: %+v", result)
	}
}

func (capturer *readAllCapturer) SetDocumentCaretPosition(context.Context, atspi.ObjectReference, atspi.ObjectID, int) error {
	capturer.nativePlacements++
	return nil
}

func TestReadAllStartsAtUnicodeOffsetAndPreservesCursorUntilSpeech(t *testing.T) {
	text := caretTextReader{webID("/text"): "Café 猫\nSecond line\n", webID("/next"): "Last line"}
	cursor := newCaretTextCursor(t, text)
	cursor.places[0].offset = 5
	reader := &readAllCapturer{caretTextReader: text, tree: cursor.tree}
	worker, _ := NewWorker(reader, time.Second)
	worker.SyncFocus(webID("/text"))
	result := worker.readEntireAll(context.Background(), cursor)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	var lines []string
	for _, line := range result.ReadAllLines {
		lines = append(lines, strings.TrimSpace(line.Contents[0].Text))
	}
	if got := strings.Join(lines, "|"); got != "猫|Second line|Last line" {
		t.Fatalf("read all = %q", got)
	}
	if cursor.places[0].offset != 5 || cursor.places[0].object.ID() != webID("/text") {
		t.Fatal("capture advanced user's cursor before speech")
	}
	result.ReadAllProgress(1)
	request := <-worker.requests
	cursor, _ = worker.followReadAll(context.Background(), cursor, request)
	if cursor.places[0].offset != 7 {
		t.Fatalf("speech progress offset = %d", cursor.places[0].offset)
	}
	if reader.nativePlacements != 0 {
		t.Fatalf("read-all progress moved the native caret %d times", reader.nativePlacements)
	}
	resumed := worker.readAll(context.Background(), context.Background(), cursor)
	if resumed.Err != nil || strings.TrimSpace(resumed.ReadAllLines[0].Contents[0].Text) != "Second line" {
		t.Fatalf("resumed = %+v", resumed)
	}
}

func TestReadAllCancellation(t *testing.T) {
	text := caretTextReader{webID("/text"): "First", webID("/next"): "Last"}
	cursor := newCaretTextCursor(t, text)
	worker, _ := NewWorker(&readAllCapturer{caretTextReader: text, tree: cursor.tree}, time.Second)
	worker.SyncFocus(webID("/text"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result := worker.readAll(ctx, ctx, cursor)
	if !errors.Is(result.Err, context.Canceled) || len(result.ReadAllLines) != 0 {
		t.Fatalf("canceled read all = %+v", result)
	}
}

// readEntireAll drives every batch of one Read All as speech would, joining
// the lines. Progress takes an index into the joined lines.
func (worker *Worker) readEntireAll(ctx context.Context, cursor *DocumentCursor) Result {
	result := worker.readAll(ctx, ctx, cursor)
	type batch struct {
		start    int
		progress func(int)
	}
	batches := []batch{{0, result.ReadAllProgress}}
	for session := result.readAllSession; session != nil && result.Err == nil; {
		next := worker.readAllBatch(ctx, session)
		batches = append(batches, batch{len(result.ReadAllLines), next.ReadAllProgress})
		result.ReadAllLines = append(result.ReadAllLines, next.ReadAllLines...)
		result.Err = next.Err
		session = next.readAllSession
	}
	result.readAllSession = nil
	result.ReadAllProgress = func(index int) {
		for position := len(batches) - 1; position >= 0; position-- {
			if index >= batches[position].start && batches[position].progress != nil {
				batches[position].progress(index - batches[position].start)
				return
			}
		}
	}
	return result
}

func TestReadAllStreamsBatchesThroughWorker(t *testing.T) {
	var body strings.Builder
	for line := 1; line <= 45; line++ {
		fmt.Fprintf(&body, "Line %d\n", line)
	}
	text := caretTextReader{webID("/text"): body.String(), webID("/next"): "Last"}
	cursor := newCaretTextCursor(t, text)
	worker, cancel := startWorker(t, &readAllCapturer{fakeCapturer: &fakeCapturer{}, caretTextReader: text, tree: cursor.tree}, time.Second)
	defer cancel()
	worker.SyncFocus(webID("/text"))
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	if err := worker.ReadAll(ctx); err != nil {
		t.Fatal(err)
	}
	var spoken []string
	var sizes []int
	for batch := 0; ; batch++ {
		result := waitResult(t, worker)
		if result.Err != nil || result.ReadAllContext != ctx || result.ReadAllContinued != (batch != 0) {
			t.Fatalf("batch %d: err=%v continued=%v", batch, result.Err, result.ReadAllContinued)
		}
		sizes = append(sizes, len(result.ReadAllLines))
		for _, line := range result.ReadAllLines {
			spoken = append(spoken, strings.TrimSpace(line.Contents[0].Text))
		}
		if result.ReadAllMore == nil {
			break
		}
		// Speech reaching the batch asks for more; repeated calls queue one batch.
		result.ReadAllMore()
		result.ReadAllMore()
	}
	if got := fmt.Sprint(sizes); got != "[1 8 32 5]" {
		t.Fatalf("batch sizes = %s", got)
	}
	if len(spoken) != 46 || spoken[0] != "Line 1" || spoken[44] != "Line 45" || spoken[45] != "Last" {
		t.Fatalf("read all lines = %q", spoken)
	}
	select {
	case result := <-worker.Results():
		t.Fatalf("duplicate batch after the end: %+v", result)
	default:
	}
}

func TestReadAllStopsBetweenBatchesWhenCanceled(t *testing.T) {
	text := caretTextReader{webID("/text"): "First\nSecond\nThird\n", webID("/next"): "Last"}
	cursor := newCaretTextCursor(t, text)
	worker, cancel := startWorker(t, &readAllCapturer{fakeCapturer: &fakeCapturer{}, caretTextReader: text, tree: cursor.tree}, time.Second)
	defer cancel()
	worker.SyncFocus(webID("/text"))
	ctx, stop := context.WithCancel(context.Background())
	if err := worker.ReadAll(ctx); err != nil {
		t.Fatal(err)
	}
	first := waitResult(t, worker)
	if first.Err != nil || len(first.ReadAllLines) != 1 || first.ReadAllMore == nil {
		t.Fatalf("first batch: %+v", first)
	}
	stop()
	first.ReadAllProgress(0)
	first.ReadAllMore()
	// Requests are ordered, so a fresh reading's first batch is the next
	// result only if the canceled continuation produced none.
	fresh, stopFresh := context.WithCancel(context.Background())
	defer stopFresh()
	if err := worker.ReadAll(fresh); err != nil {
		t.Fatal(err)
	}
	if next := waitResult(t, worker); next.ReadAllContinued || next.ReadAllContext != fresh {
		t.Fatalf("canceled reading continued: continued=%v", next.ReadAllContinued)
	}
}

type focusedTextCapturer struct {
	*fakeCapturer
	tree *atspi.AccessibleTree
	text []rune
	size int
}

func (capturer *focusedTextCapturer) CaptureDocument(ctx context.Context, _ atspi.ObjectID) (*atspi.AccessibleTree, error) {
	return capturer.tree, ctx.Err()
}

func (capturer *focusedTextCapturer) ReadFocusedText(_ context.Context, _ atspi.ObjectID, from int) (atspi.DocumentContent, error) {
	from = max(from, 0)
	end := min(len(capturer.text), from+capturer.size)
	return atspi.DocumentContent{Snapshot: atspi.Snapshot{Role: "entry", CharacterCount: len(capturer.text)},
		Start: from, End: end, Text: string(capturer.text[from:end])}, nil
}

func TestReadAllFocusedTextStreamsBatches(t *testing.T) {
	tree, _ := webCursor(t)
	capturer := &focusedTextCapturer{fakeCapturer: &fakeCapturer{}, tree: tree, text: []rune("ä1\nä2\nä3\nä4\nä5\n"), size: 6}
	worker, cancel := startWorker(t, capturer, time.Second)
	defer cancel()
	worker.SyncFocus(webID("/chrome"))
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	if err := worker.ReadAll(ctx); err != nil {
		t.Fatal(err)
	}
	var spoken []string
	for batch := 0; ; batch++ {
		result := waitResult(t, worker)
		if result.Err != nil || result.ReadAllContinued != (batch != 0) {
			t.Fatalf("batch %d: %+v", batch, result)
		}
		for _, line := range result.ReadAllLines {
			part := line.Contents[0]
			if part.Start != 3*len(spoken) || part.Snapshot.Role != "text" {
				t.Fatalf("line %d starts at %d with role %q", len(spoken), part.Start, part.Snapshot.Role)
			}
			spoken = append(spoken, strings.TrimSpace(part.Text))
		}
		if result.ReadAllMore == nil {
			break
		}
		result.ReadAllMore()
	}
	if got := strings.Join(spoken, " "); got != "ä1 ä2 ä3 ä4 ä5" {
		t.Fatalf("read all lines = %q", got)
	}
}
