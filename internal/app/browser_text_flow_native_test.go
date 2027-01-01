// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/review"
)

// Short blocks read as one line however narrow the page is, longer ones never
// end a line inside a word, and small images read with the text beside them.
func TestNativeBrowserTextFlow(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" && os.Getenv("CTHULHU_NATIVE_FIREFOX") != "1" {
		t.Skip("requires private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	fixture := startDiscussionFixture(t, ctx)
	read := func(start, step review.DocumentCaretCommand) []string {
		var lines []string
		for command := start; len(lines) < 60; command = step {
			result := fixture.caret(command)
			if result.Err != nil || !result.Moved {
				break
			}
			text := strings.Join(strings.Fields(result.DocumentCaretText), " ")
			if text == "" {
				text = result.DocumentPosition.Snapshot.Name
			}
			lines = append(lines, text)
		}
		return lines
	}
	const paragraph = "Typically a list-style-type property or a text-to-speech, earcon-based reader with PulseAudio-based and GStreamer-based applications https://example.com/a/very/long/path/to/one/page then plain words until the very end."
	const codeLines = "first --option=value ~/.config/program/settings.d/50-example.conf done here now second line of this code, which is long enough that it wraps"
	before := []string{"Discussion start", "Automatic profile selection", "Look up screen reader in the free dictionary.", "Assistive tools Screen readers", "Short words", "after a break"}
	after := []string{"• frame Deprecated", "• Warning Hot surface", "Before", "large chart", "after", "Visit", "project page", "today", "End of page."}
	check := func(direction string, lines []string) {
		if len(lines) < len(before)+len(after)+4 || !slices.Equal(lines[:len(before)], before) || !slices.Equal(lines[len(lines)-len(after):], after) {
			t.Fatalf("reading %s: %q", direction, lines)
		}
		rows := lines[len(before) : len(lines)-len(after)]
		code := slices.IndexFunc(rows, func(row string) bool { return strings.HasPrefix(row, "first --option") })
		if code < 0 || strings.Join(rows[code:], " ") != codeLines || !slices.ContainsFunc(rows, func(row string) bool { return strings.HasPrefix(row, "second line") }) {
			t.Fatalf("reading %s split a word of code: %q", direction, rows)
		}
		rows = rows[:code]
		// Joining whole words with spaces gives the text back; half words do not.
		if strings.Join(rows, " ") != paragraph {
			t.Fatalf("reading %s split a word: %q", direction, rows)
		}
	}
	check("down", read(review.CaretDocumentStart, review.CaretNextLine))
	lines := read(review.CaretDocumentEnd, review.CaretPreviousLine)
	slices.Reverse(lines)
	check("up", lines)
}
