// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/review"
)

func TestNativeBrowserListMarkers(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" && os.Getenv("CTHULHU_NATIVE_FIREFOX") != "1" {
		t.Skip("requires private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	fixture := startDiscussionFixture(t, ctx)
	result := fixture.caret(review.CaretDocumentStart)
	lines := []string{discussionLineText(result)}
	for range 40 {
		if result = fixture.caret(review.CaretNextLine); result.Err != nil || !result.Moved {
			break
		}
		lines = append(lines, discussionLineText(result))
	}
	want := []string{
		"Discussion start", "• Plain item", "• Paragraph item", "• Block item", "1. Numbered item", "Second paragraph",
		"2. Nested block", "• Wrapped item second row", "• Outer item", "◦ Inner item",
		"• Linked item with text", "• Bold item with text", "• Written bullet", "Label", "Value", "• Heading item",
		"•", "Code item", "After the lists.",
	}
	if os.Getenv("CTHULHU_NATIVE_FIREFOX") == "1" {
		// Firefox does not name a bullet the page wrote, so it stays separate.
		index := slices.Index(want, "• Written bullet")
		want = slices.Replace(want, index, index+1, "•", "Written bullet")
	}
	if !slices.Equal(lines, want) {
		t.Fatalf("reading down:\n got %q\nwant %q", lines, want)
	}
	for index := len(want) - 2; index >= 0; index-- {
		fixture.up(want[index])
	}
	// A jump to a heading beside a bullet leaves that whole line afterwards.
	fixture.caret(review.CaretDocumentStart)
	if result := fixture.move(review.DocumentHeading, 0, false); result.Err != nil || !result.Moved {
		t.Fatalf("heading: %+v", result.Err)
	}
	fixture.up("Value")
	fixture.down("• Heading item")
	fixture.caret(review.CaretDocumentStart)
	for range 2 {
		if result := fixture.move(review.DocumentListItem, 0, false); result.Err != nil || !result.Moved {
			t.Fatalf("list item: %+v", result.Err)
		}
	}
	fixture.down("• Block item")
}
