// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestNativeBrowserTextErrors(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_TEXT_ERRORS") != "1" {
		t.Skip("requires private browser proofing fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	adapter := New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer adapter.Stop(context.Background())
	if out, err := exec.CommandContext(ctx, "xdotool", "key", "F9").CombinedOutput(); err != nil {
		t.Fatalf("focus: %s: %v", out, err)
	}
	for {
		select {
		case <-ctx.Done():
			t.Fatal("missing proofing editor focus", ctx.Err())
		case event := <-adapter.Events():
			if (event.Type != FocusEvent && event.Type != FocusedStateEvent) || event.Source.Name != "Proofing editor" {
				continue
			}
			if os.Getenv("CTHULHU_NATIVE_FIREFOX") != "1" && (!event.Source.Misspelled || !event.Source.GrammarError) {
				t.Fatal("embedded editor proofing metadata missing", event.Source.TextAttributeRuns)
			}
			spelling, grammar, err := readProofing(ctx, t, adapter, event.Source.ID())
			for errors.Is(err, ErrStaleSnapshot) || errors.Is(err, ErrIncompleteTree) || errors.Is(err, ErrStaleText) {
				// Focus can still be changing the editor. The reader captures
				// again in that case too.
				spelling, grammar, err = readProofing(ctx, t, adapter, event.Source.ID())
			}
			if err != nil {
				t.Fatal(err)
			}
			// This Firefox build does not export ARIA proofing spans as text
			// attributes. Its real dictionary check below is the native proof.
			if os.Getenv("CTHULHU_NATIVE_FIREFOX") != "1" && (!spelling || !grammar) {
				t.Fatalf("proofing markers missing: spelling=%v grammar=%v", spelling, grammar)
			}
			if os.Getenv("CTHULHU_NATIVE_FIREFOX") != "1" {
				return
			}
			goto spellingProbe
		}
	}

spellingProbe:
	if out, err := exec.CommandContext(ctx, "xdotool", "key", "F10").CombinedOutput(); err != nil {
		t.Fatalf("spelling focus: %s: %v", out, err)
	}
	if out, err := exec.CommandContext(ctx, "xdotool", "key", "space").CombinedOutput(); err != nil {
		t.Fatalf("typing: %s: %v", out, err)
	}
	for {
		select {
		case <-ctx.Done():
			t.Fatal("spell checker did not publish a spelling attribute change", ctx.Err())
		case event := <-adapter.Events():
			if event.Source.Name != "Native spelling editor" {
				continue
			}
			t.Logf("native spelling type=%s caret=%d word=%q range=%d:%d spelling=%v", event.Type, event.Source.BrailleCaret, event.Source.CaretWord, event.Source.CaretWordStart, event.Source.CaretWordEnd, event.Source.Misspelled)
			if event.Type != TextAttributesChangedEvent || !event.Source.Misspelled {
				continue
			}
			if event.Source.GrammarError || event.Source.CaretWord != "qzxqzx" {
				t.Fatalf("wrong proofing word: %+v", event.Source)
			}
			return
		}
	}
}

func readProofing(ctx context.Context, t *testing.T, adapter *Adapter, focus ObjectID) (spelling, grammar bool, err error) {
	t.Helper()
	tree, err := adapter.CaptureDocument(ctx, focus)
	if err != nil {
		return false, false, err
	}
	ref, err := tree.Reference(focus)
	if err != nil {
		return false, false, err
	}
	document, err := tree.Document(ctx, ref)
	if err != nil {
		return false, false, err
	}
	for _, node := range document.Nodes {
		if node.Snapshot.CharacterCount == 0 {
			continue
		}
		line, err := adapter.ReadDocumentCaret(ctx, node.Reference, 0, DocumentCaretLine)
		if err != nil {
			return false, false, err
		}
		t.Logf("role=%s text=%q spelling=%v grammar=%v", node.Snapshot.Role, line.Text, line.Misspelled, line.GrammarError)
		spelling = spelling || line.Misspelled
		grammar = grammar || line.GrammarError
	}
	return spelling, grammar, nil
}
