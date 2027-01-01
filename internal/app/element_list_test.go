// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/review"
)

type elementTestSource struct {
	names    map[review.DocumentTarget][]string
	err      error
	selected chan string
}

func (source *elementTestSource) ListDocument(_ context.Context, target review.DocumentTarget, _ int) (review.DocumentListSnapshot, error) {
	list := review.DocumentListSnapshot{Target: target, Selected: 1}
	for _, name := range source.names[target] {
		list.Entries = append(list.Entries, review.DocumentListEntry{DocumentPosition: review.DocumentPosition{Snapshot: atspi.Snapshot{Name: name, Role: "link"}}})
	}
	return list, source.err
}

func (source *elementTestSource) SelectDocumentList(list review.DocumentListSnapshot, index int) error {
	source.selected <- list.Entries[index].Snapshot.Name
	return nil
}

func TestElementListFiltersChangesTypeAndSelects(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	source := &elementTestSource{selected: make(chan string, 1), names: map[review.DocumentTarget][]string{
		review.DocumentLink:    {"Home", "News today", "Contact", "Old news"},
		review.DocumentHeading: {"Latest news", "Weather"},
	}}
	output := &ocrTestOutput{speech: make(chan speechRequest, 16)}
	ui := &internalUI{keys: &uiTestKeys{}, documents: source, speech: output, gate: &focusGate{}, events: make(chan input.CommandEvent, 16), done: make(chan struct{})}
	go ui.run(ctx)
	defer func() { cancel(); <-ui.done }()
	wait := func(want string) {
		t.Helper()
		select {
		case message := <-output.speech:
			if message.Text != want {
				t.Fatalf("said %q, want %q", message.Text, want)
			}
		case <-ctx.Done():
			t.Fatalf("missing %q", want)
		}
	}
	key := func(symbol uint32, text string) {
		ui.Handle(input.CommandEvent{Command: input.InternalUIKey, UISession: 1, Text: text, Chord: input.CommandChord{Symbol: symbol}})
	}
	chose := func(want string) {
		t.Helper()
		select {
		case got := <-source.selected:
			if got != want {
				t.Fatalf("selected %q, want %q", got, want)
			}
		case <-ctx.Done():
			t.Fatalf("%q was not selected", want)
		}
	}
	const tab, enter, down, escape, backspace = 0xff09, 0xff0d, 0xff54, 0xff1b, 0xff08

	ui.Handle(input.CommandEvent{Command: input.ShowElementList})
	wait("Element list. Links: 4 items found. News today")
	key(tab, "")
	wait("Filter, edit: ")
	key('O', "O")
	wait("O. 4 items")
	key('l', "l")
	wait("l. 1 item")
	// Enter in the filter opens the chosen match without tabbing back.
	key(enter, "")
	chose("Old news")

	// The filter starts empty again. The row stays put while it still matches.
	ui.Handle(input.CommandEvent{Command: input.ShowElementList})
	wait("Element list. Links: 4 items found. News today")
	key(tab, "")
	wait("Filter, edit: ")
	key('n', "n")
	wait("n. 3 items")
	key('z', "z")
	wait("z. 0 items")
	key(enter, "")
	wait("No matches")
	key(backspace, "")
	select {
	case message := <-output.speech:
		if want := "3 items"; len(message.Text) < len(want) || message.Text[len(message.Text)-len(want):] != want {
			t.Fatalf("said %q", message.Text)
		}
	case <-ctx.Done():
		t.Fatal("deleting did not refresh the list")
	}
	key(tab, "")
	wait("Element type combo box Links")
	key(down, "")
	wait("Headings: 1 item found. Latest news")
	key(down, "")
	wait("Form fields: 0 items found")
	key(escape, "")

	// The last type is remembered, and a page without any still opens the form.
	ui.Handle(input.CommandEvent{Command: input.ShowElementList})
	wait("Element list. Form fields: 0 items found")
	key(escape, "")
	source.err = atspi.ErrNotInDocument
	ui.Handle(input.CommandEvent{Command: input.ShowElementList})
	wait("Not in web document content.")
	select {
	case name := <-source.selected:
		t.Fatalf("unexpected selection %q", name)
	default:
	}
}

func TestElementKindsCoverEveryListOnce(t *testing.T) {
	seen := make(map[input.Command]bool)
	for _, kind := range elementKinds() {
		if kind.Level != 0 || seen[kind.Command] || documentListTarget(kind) == 0 {
			t.Errorf("bad element type %+v", kind)
		}
		seen[kind.Command] = true
	}
	for _, binding := range input.DocumentListBindings() {
		if binding.Level == 0 && !seen[binding.Command] {
			t.Errorf("missing %s", binding.Command)
		}
	}
}
