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

// A line break ends its row without adding a blank one. Only rows that are
// really empty are blank stops.
func TestNativeBrowserLineBreaks(t *testing.T) {
	firefox := os.Getenv("CTHULHU_NATIVE_FIREFOX") == "1"
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" && !firefox {
		t.Skip("requires private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	fixture := startDiscussionFixture(t, ctx)
	// An empty row must show as such, without the name of its object.
	spokenRow := func(result review.Result) string {
		if result.DocumentPosition.Snapshot.Role == "button" {
			return result.DocumentPosition.Snapshot.Name
		}
		return strings.Join(strings.Fields(result.DocumentCaretText), " ")
	}
	read := func(start, step review.DocumentCaretCommand) []string {
		result := fixture.caret(start)
		lines := []string{spokenRow(result)}
		for range 50 {
			if result = fixture.caret(step); result.Err != nil || !result.Moved {
				break
			}
			lines = append(lines, spokenRow(result))
			if raw := result.DocumentCaretRawText; lines[len(lines)-1] == "coded second" && !strings.HasPrefix(raw, "    ") {
				t.Errorf("code line lost its indentation: %q", raw)
			}
		}
		return lines
	}
	want := []string{
		"Discussion start", "A bold phrase, slanted words and a cited link.", "First row", "second row", "Before the gap", "", "after the gap",
		"Bold row", "Linked row", "plain row", "Press", "after the button", "Inner paragraph", "", "after the block", "",
		"• Item row", "second item row", "Trailing break", "Code one", "", "Code two",
		"Coded first", "coded second", "", "coded last", "Full", "", "Wrapped words next words", "End of page.",
	}
	if firefox {
		// Blank text between blocks of a container is layout there.
		index := slices.Index(want, "after the block")
		want = slices.Delete(want, index-1, index)
	}
	if lines := read(review.CaretDocumentStart, review.CaretNextLine); !slices.Equal(lines, want) {
		t.Fatalf("reading down:\n got %q\nwant %q", lines, want)
	}
	slices.Reverse(want)
	if lines := read(review.CaretDocumentEnd, review.CaretPreviousLine); !slices.Equal(lines, want) {
		t.Fatalf("reading up:\n got %q\nwant %q", lines, want)
	}
}
