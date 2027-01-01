// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/review"
)

type fakeTextReviewer struct {
	interest       review.Interest
	window, status review.WindowText
	err            error
}

func (fake *fakeTextReviewer) Focus() atspi.ObjectID {
	return atspi.ObjectID{BusName: ":1.1", Path: "/focus"}
}
func (fake *fakeTextReviewer) ObjectOfInterest(context.Context) (review.Interest, error) {
	return fake.interest, nil
}
func (fake *fakeTextReviewer) ReadWindow(context.Context) (review.WindowText, error) {
	return fake.window, fake.err
}
func (fake *fakeTextReviewer) ReadStatusBar(context.Context) (review.WindowText, error) {
	return fake.status, fake.err
}

type fakeTextSource struct {
	text   string
	err    error
	object atspi.ObjectID
	offset int
}

func (fake *fakeTextSource) ReadSelectedText(_ context.Context, focus atspi.ObjectID) (string, error) {
	fake.object = focus
	return fake.text, fake.err
}
func (fake *fakeTextSource) ReadLinkAddress(_ context.Context, object atspi.ObjectID, offset int) (string, error) {
	fake.object, fake.offset = object, offset
	return fake.text, fake.err
}

func TestSelectedTextAndLinkMessages(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	link := atspi.ObjectID{BusName: ":1.1", Path: "/link"}
	reviewer := &fakeTextReviewer{interest: review.Interest{Object: link, Offset: 3}}
	for _, test := range []struct {
		source    fakeTextSource
		selection string
		chunks    []string
		address   string
	}{
		{fakeTextSource{text: "One line"}, "One line", []string{"One line"}, "One line"},
		{fakeTextSource{text: "First line\n\n  Second line\n"}, "First line Second line", []string{"First line", "Second line"}, "First line\n\n  Second line\n"},
		{fakeTextSource{text: " "}, "white space", []string{"white space"}, " "},
		{fakeTextSource{err: atspi.ErrNoSelection}, "No selected text.", nil, "Not on a link."},
		{fakeTextSource{err: atspi.ErrNotLink}, "Could not read the selected text.", nil, "Not on a link."},
	} {
		queue := &titleProbeQueue{}
		source := test.source
		readSelectedText(t.Context(), logger, reviewer, &source, queue)
		if source.object != reviewer.Focus() {
			t.Errorf("selection read from %v", source.object)
		}
		readLinkAddress(t.Context(), logger, reviewer, &source, queue)
		if source.object != link || source.offset != 3 {
			t.Errorf("link read from %v at %d", source.object, source.offset)
		}
		if len(queue.requests) != 2 || queue.requests[0].Text != test.selection || !slices.Equal(queue.requests[0].Chunks, test.chunks) || queue.requests[1].Text != test.address {
			t.Errorf("%+v: said %+v", test.source, queue.requests)
		}
		for _, request := range queue.requests {
			if request.origin == speechOriginLocal {
				t.Errorf("unverified text marked for export: %+v", request)
			}
		}
	}
	queue := &titleProbeQueue{}
	readLinkAddress(t.Context(), logger, reviewer, &fakeTextSource{}, queue)
	readLinkAddress(t.Context(), logger, reviewer, nil, queue)
	readSelectedText(t.Context(), logger, reviewer, nil, queue)
	want := []string{"This link has no address.", "Not on a link.", "No selected text."}
	for index, request := range queue.requests {
		if request.Text != want[index] {
			t.Errorf("said %q, want %q", request.Text, want[index])
		}
	}
}

func TestWindowAndStatusBarMessages(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	for _, test := range []struct {
		name           string
		reviewer       fakeTextReviewer
		window, status string
		windowChunks   []string
	}{
		{"text", fakeTextReviewer{window: review.WindowText{Title: "Example", Lines: []string{"One", "Two"}}, status: review.WindowText{Title: "Example", Lines: []string{"Ready"}}},
			"Example One Two", "Ready", []string{"Example", "One", "Two"}},
		{"title already shown", fakeTextReviewer{window: review.WindowText{Title: "Example", Lines: []string{"Example", "Two"}}},
			"Example Two", "The status bar is empty.", []string{"Example", "Two"}},
		{"no status bar", fakeTextReviewer{err: review.ErrNoStatusBar}, "Could not read the window.", "Status bar not found.", nil},
		{"nothing shown", fakeTextReviewer{err: review.ErrNoReviewContent}, "No visible content.", "Status bar not found.", nil},
		{"failure", fakeTextReviewer{err: errors.New("no answer")}, "Could not read the window.", "Could not read the window.", nil},
	} {
		queue := &titleProbeQueue{}
		readWindowText(t.Context(), logger, &test.reviewer, false, queue)
		readWindowText(t.Context(), logger, &test.reviewer, true, queue)
		if len(queue.requests) != 2 || queue.requests[0].Text != test.window || !slices.Equal(queue.requests[0].Chunks, test.windowChunks) || queue.requests[1].Text != test.status {
			t.Errorf("%s: said %+v", test.name, queue.requests)
		}
	}
}
