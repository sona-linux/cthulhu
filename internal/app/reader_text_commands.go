// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/presentation"
	"git.stormux.org/storm/cthulhu/internal/review"
)

const (
	textCommandTimeout   = 2 * time.Second
	windowCommandTimeout = 5 * time.Second
)

type textCommandSource interface {
	ReadSelectedText(context.Context, atspi.ObjectID) (string, error)
	ReadLinkAddress(context.Context, atspi.ObjectID, int) (string, error)
}

// textReviewer is the part of the review worker these commands need.
type textReviewer interface {
	Focus() atspi.ObjectID
	ObjectOfInterest(context.Context) (review.Interest, error)
	ReadWindow(context.Context) (review.WindowText, error)
	ReadStatusBar(context.Context) (review.WindowText, error)
}

// These commands run beside the command loop: a slow application must not
// delay the next key. Their text comes straight from an application, so it is
// never marked as safe to send to a remote session unless its sources say so.

func readSelectedText(ctx context.Context, logger *slog.Logger, worker textReviewer, source textCommandSource, speech speechEnqueuer) {
	message := i18n.T("No selected text.")
	if source != nil && worker.Focus().Valid() {
		lookup, cancel := context.WithTimeout(ctx, textCommandTimeout)
		defer cancel()
		text, err := source.ReadSelectedText(lookup, worker.Focus())
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			lines := spokenLines(text)
			if len(lines) == 0 {
				lines = []string{presentation.FlatReviewText(text, false)}
			}
			speech.Enqueue(speechRequest{Text: strings.Join(lines, " "), Chunks: lines, Role: "text", Cause: "selected-text"})
			return
		}
		var cells *atspi.SelectedCellsError
		if errors.As(err, &cells) {
			lines := selectedCellLines(*cells)
			speech.Enqueue(speechRequest{Text: strings.Join(lines, " "), Chunks: lines, Role: "text", Cause: "selected-text"})
			return
		}
		if !errors.Is(err, atspi.ErrNoSelection) {
			logger.Debug("selected text unavailable", "error", err)
			message = i18n.T("Could not read the selected text.")
		}
	}
	speech.Enqueue(speechRequest{Text: message, Role: "system", Cause: "selected-text"})
}

// selectedCellLines speaks the filled cells, then which cells are selected. A
// selection too large to read has only the second part.
func selectedCellLines(cells atspi.SelectedCellsError) []string {
	var lines []string
	for _, text := range cells.Texts {
		lines = append(lines, text+",")
	}
	if len(lines) == 0 && cells.Selection.Kind == "cells" && cells.Selection.Complete {
		lines = append(lines, i18n.T("blank")+",")
	}
	return append(lines, presentation.LibreOfficeSelectionText(cells.Selection, "selected"))
}

func readLinkAddress(ctx context.Context, logger *slog.Logger, worker textReviewer, source textCommandSource, speech speechEnqueuer) {
	message := i18n.T("Not on a link.")
	if source != nil {
		lookup, cancel := context.WithTimeout(ctx, textCommandTimeout)
		defer cancel()
		interest, err := worker.ObjectOfInterest(lookup)
		address := ""
		if err == nil {
			address, err = source.ReadLinkAddress(lookup, interest.Object, interest.Offset)
		}
		if ctx.Err() != nil {
			return
		}
		switch {
		case err == nil && address != "":
			message = address
		case err == nil:
			message = i18n.T("This link has no address.")
		case !errors.Is(err, atspi.ErrNotLink):
			logger.Debug("link address unavailable", "error", err)
		}
	}
	speech.Enqueue(speechRequest{Text: message, Role: "system", Cause: "link-address"})
}

func readWindowText(ctx context.Context, logger *slog.Logger, worker textReviewer, statusBar bool, speech speechEnqueuer) {
	cause, message := "read-window", i18n.T("Could not read the window.")
	if statusBar {
		cause, message = "status-bar", i18n.T("Status bar not found.")
	}
	lookup, cancel := context.WithTimeout(ctx, windowCommandTimeout)
	defer cancel()
	read := worker.ReadWindow
	if statusBar {
		read = worker.ReadStatusBar
	}
	text, err := read(lookup)
	if ctx.Err() != nil {
		return
	}
	lines := text.Lines
	if !statusBar && text.Title != "" && (len(lines) == 0 || lines[0] != text.Title) {
		lines = append([]string{text.Title}, lines...)
	}
	if err == nil && text.Completeness.Incomplete() {
		logger.Debug("window text incomplete", "omitted_text_objects", text.Completeness.OmittedObjects,
			"unavailable_subtrees", text.Completeness.UnavailableSubtrees)
	}
	switch {
	case err == nil && len(lines) != 0:
		role := "text"
		if statusBar {
			role = "system"
		}
		speech.Enqueue(speechRequest{origin: reviewSpeechOrigin(text.SourceContexts...), Text: strings.Join(lines, " "), Chunks: lines, Role: role, Cause: cause})
		return
	case err == nil && statusBar:
		message = i18n.T("The status bar is empty.")
	case errors.Is(err, review.ErrNoStatusBar):
	case errors.Is(err, review.ErrNoReviewContent):
		if !statusBar {
			message = i18n.T("No visible content.")
		}
	default:
		logger.Debug("window text unavailable", "status_bar", statusBar, "error", err)
		message = i18n.T("Could not read the window.")
	}
	speech.Enqueue(speechRequest{Text: message, Role: "system", Cause: cause})
}

func spokenLines(text string) []string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
