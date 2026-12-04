// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version.
//
// This program is distributed in the hope that it will be useful, but WITHOUT
// ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for
// more details.
//
// You should have received a copy of the GNU General Public License along with
// this program. If not, see <https://www.gnu.org/licenses/gpl-3.0.html>.

package atspi

/*
#cgo pkg-config: atspi-2
#include "adapter_native.h"
#include <string.h>
// Bound the Go copy even when an application returns an oversized line.
static int review_text_length(const gchar *text, int limit) {
 if (!text) return -1;
 return (int)strnlen(text, limit + 1);
}
*/
import "C"

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// Expansion follows ScriptUtilities.expandEOCs for the captured line only.
// All native references stay on the GLib owner. Bound nested provider work
// and output separately; one native call is also bounded by libatspi's timeout.
type embeddedTextBudget struct {
	nodes, characters        int
	deadline                 time.Time
	incomplete               bool
	captureErrors            bool
	misspelled, grammarError bool
}

// The display text may expand, but every offset continues to describe RawText.
// Keep the same bounded expansion and recovery rules for browse reads and
// native caret snapshots.
func expandNativeDocumentText(ctx context.Context, source *C.AtspiAccessible, snapshot Snapshot, line DocumentCaretText) DocumentCaretText {
	line.RawText = line.Text
	if snapshot.Editable || snapshot.Role == "password text" || snapshot.Role == "terminal" || !strings.ContainsRune(line.Text, '\ufffc') {
		return line
	}
	deadline := time.Now().Add(100 * time.Millisecond)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	budget := embeddedTextBudget{nodes: 32, characters: maxSnapshotFieldLength, deadline: deadline}
	expanded := expandNativeEmbeddedText(source, line.Text, line.Start, 0, &budget)
	line.applyExpandedText(expanded, snapshot.Name, budget.incomplete)
	return line
}

func expandNativeEmbeddedText(source *C.AtspiAccessible, content string, start, depth int, budget *embeddedTextBudget) string {
	var result strings.Builder
	offset := start - 1
	for _, char := range content {
		offset++
		if budget.characters <= 0 {
			budget.incomplete = true
			break
		}
		if char != '\ufffc' {
			result.WriteRune(char)
			budget.characters--
			continue
		}
		if depth >= 8 || budget.nodes <= 0 || time.Now().After(budget.deadline) {
			budget.incomplete = true
			continue
		}
		budget.nodes--
		result.WriteString(expandNativeEmbeddedChild(source, offset, depth+1, budget))
	}
	return result.String()
}

func expandNativeEmbeddedChild(source *C.AtspiAccessible, offset, depth int, budget *embeddedTextBudget) string {
	hypertext := C.atspi_accessible_get_hypertext_iface(source)
	if hypertext == nil {
		budget.incomplete = true
		return ""
	}
	defer C.g_object_unref(C.gpointer(hypertext))
	var nativeErr *C.GError
	index := C.atspi_hypertext_get_link_index(hypertext, C.gint(offset), &nativeErr)
	if nativeErr != nil {
		C.g_error_free(nativeErr)
		budget.incomplete = true
		return ""
	}
	if index < 0 {
		budget.incomplete = true
		return ""
	}
	link := C.atspi_hypertext_get_link(hypertext, index, nil)
	if link == nil {
		budget.incomplete = true
		return ""
	}
	defer C.g_object_unref(C.gpointer(link))
	child := C.atspi_hyperlink_get_object(link, 0, nil)
	if child == nil {
		budget.incomplete = true
		return ""
	}
	defer C.g_object_unref(C.gpointer(child))
	role := C.atspi_accessible_get_role(child, nil)
	if role == C.ATSPI_ROLE_PASSWORD_TEXT {
		return ""
	}
	text := C.atspi_accessible_get_text_iface(child)
	if text == nil {
		budget.incomplete = true
		return ""
	}
	defer C.g_object_unref(C.gpointer(text))
	count := C.atspi_text_get_character_count(text, nil)
	if count <= 0 || time.Now().After(budget.deadline) {
		budget.incomplete = true
		return ""
	}
	if count > C.gint(maxSnapshotFieldLength) {
		budget.incomplete = true
	}
	content := C.atspi_text_get_text(text, 0, min(count, C.gint(maxSnapshotFieldLength)), nil)
	if content == nil {
		budget.incomplete = true
		return ""
	}
	defer C.g_free(C.gpointer(content))
	length := int(C.review_text_length(content, C.int(maxSnapshotFieldLength*utf8.UTFMax)))
	if length < 0 || length > maxSnapshotFieldLength*utf8.UTFMax {
		budget.incomplete = true
		return ""
	}
	value := C.GoStringN(content, C.int(length))
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) != min(int(count), maxSnapshotFieldLength) {
		budget.incomplete = true
	}
	if budget.captureErrors && time.Now().Before(budget.deadline) {
		spelling, grammar := nativeTextErrors(text, 0, min(int(count), maxSnapshotFieldLength))
		budget.misspelled = budget.misspelled || spelling
		budget.grammarError = budget.grammarError || grammar
	}
	expanded := expandNativeEmbeddedText(child, value, 0, depth, budget)
	switch role {
	case C.ATSPI_ROLE_HEADING, C.ATSPI_ROLE_LIST, C.ATSPI_ROLE_LIST_ITEM, C.ATSPI_ROLE_PARAGRAPH,
		C.ATSPI_ROLE_SECTION, C.ATSPI_ROLE_TABLE, C.ATSPI_ROLE_TABLE_CELL, C.ATSPI_ROLE_TABLE_ROW:
		if budget.characters > 0 {
			expanded += " "
			budget.characters--
		}
	}
	return expanded
}

type nativeReviewText struct {
	text     *C.AtspiText
	terminal bool
	// Exact range rectangles belong to one synchronous text capture. Reuse
	// block measurements during clipping without retaining state across commands.
	boundsCache map[[2]int]Rectangle
}

func (source nativeReviewText) count(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var nativeErr *C.GError
	count := C.atspi_text_get_character_count(source.text, &nativeErr)
	if nativeErr != nil {
		C.g_error_free(nativeErr)
		return 0, errors.New("query review character count")
	}
	if source.terminal && count > 0 {
		return terminalCharacterCount(ctx, int(count), source.characterExists)
	}
	return int(count), ctx.Err()
}

func (source nativeReviewText) characterExists(ctx context.Context, offset int) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	var nativeErr *C.GError
	text := C.atspi_text_get_text(source.text, C.gint(offset), C.gint(offset+1), &nativeErr)
	if text != nil {
		defer C.g_free(C.gpointer(text))
	}
	if nativeErr != nil {
		C.g_error_free(nativeErr)
		return false, errors.New("query terminal review character")
	}
	length := int(C.review_text_length(text, C.int(utf8.UTFMax)))
	if length < 0 || length > utf8.UTFMax {
		return false, errors.New("invalid terminal review character")
	}
	value := C.GoStringN(text, C.int(length))
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 1 {
		return false, errors.New("invalid terminal review character")
	}
	return length != 0, ctx.Err()
}

func (source nativeReviewText) line(ctx context.Context, offset int) (TextRange, error) {
	if err := ctx.Err(); err != nil {
		return TextRange{}, err
	}
	var nativeErr *C.GError
	line := C.cthulhu_text_get_string_at_offset(source.text, C.gint(offset), C.ATSPI_TEXT_GRANULARITY_LINE, &nativeErr)
	if line != nil {
		defer C.g_boxed_free(C.atspi_text_range_get_type(), C.gpointer(line))
	}
	if nativeErr != nil {
		C.g_error_free(nativeErr)
		return TextRange{}, errors.New("query review line")
	}
	if line == nil {
		return TextRange{}, errors.New("missing review line")
	}
	length := int(C.review_text_length(line.content, C.int(maxReviewLineCharacters*utf8.UTFMax)))
	if length < 0 || length > maxReviewLineCharacters*utf8.UTFMax {
		return TextRange{}, errReviewLineTooLong
	}
	return TextRange{Start: int(line.start_offset), End: int(line.end_offset), Text: C.GoStringN(line.content, C.int(length))}, ctx.Err()
}

func (source nativeReviewText) viewport(ctx context.Context, start, end int, clip Rectangle) ([]TextRange, error) {
	return pointReviewViewport(ctx, source, start, end, clip)
}

func (source nativeReviewText) offsetAtPoint(ctx context.Context, x, y int32) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var nativeErr *C.GError
	offset := C.atspi_text_get_offset_at_point(source.text, C.gint(x), C.gint(y), C.ATSPI_COORD_TYPE_SCREEN, &nativeErr)
	if nativeErr != nil {
		C.g_error_free(nativeErr)
		return 0, errors.New("query review offset at point")
	}
	return int(offset), ctx.Err()
}

func (source nativeReviewText) textSpan(ctx context.Context, start, end int) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if end <= start || end-start > maxReviewBoundsCharacters {
		return "", errors.New("invalid review span request")
	}
	var nativeErr *C.GError
	content := C.atspi_text_get_text(source.text, C.gint(start), C.gint(end), &nativeErr)
	if content != nil {
		defer C.g_free(C.gpointer(content))
	}
	if nativeErr != nil {
		C.g_error_free(nativeErr)
		return "", errors.New("query review text span")
	}
	length := int(C.review_text_length(content, C.int((end-start)*utf8.UTFMax)))
	if length < 0 || length > (end-start)*utf8.UTFMax {
		return "", errors.New("invalid review span length")
	}
	value := C.GoStringN(content, C.int(length))
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) != end-start {
		return "", errors.New("invalid review span offsets or content")
	}
	return value, ctx.Err()
}

func (source nativeReviewText) bounds(ctx context.Context, start, end int) (Rectangle, error) {
	rect, err := boundedReviewBounds(ctx, start, end, source.rangeBounds)
	if err != nil {
		return Rectangle{}, err
	}
	return rect, ctx.Err()
}

func (source nativeReviewText) rangeBounds(ctx context.Context, start, end int) (Rectangle, error) {
	if err := ctx.Err(); err != nil {
		return Rectangle{}, err
	}
	key := [2]int{start, end}
	if bounds, known := source.boundsCache[key]; known {
		return bounds, nil
	}
	var nativeErr *C.GError
	bounds := C.atspi_text_get_range_extents(source.text, C.gint(start), C.gint(end), C.ATSPI_COORD_TYPE_SCREEN, &nativeErr)
	if bounds != nil {
		defer C.g_free(C.gpointer(bounds))
	}
	if nativeErr != nil {
		err := nativeError("query review range bounds", nativeErr)
		C.g_error_free(nativeErr)
		return Rectangle{}, err
	}
	if bounds == nil {
		return Rectangle{}, errors.New("missing review range bounds")
	}
	rect := Rectangle{int32(bounds.x), int32(bounds.y), int32(bounds.width), int32(bounds.height)}
	if err := ctx.Err(); err != nil {
		return Rectangle{}, err
	}
	if source.boundsCache != nil {
		source.boundsCache[key] = rect
	}
	return rect, nil
}

// Only called from captureNativeTree on the adapter's GLib thread. Unsupported,
// hidden, protected, and failed text queries remain unavailable to review.
func textFromNative(ctx context.Context, accessible *C.AtspiAccessible, geometry Geometry, snapshot Snapshot, clip Rectangle) (VisibleText, error) {
	if err := ctx.Err(); err != nil {
		return VisibleText{}, err
	}
	if !geometry.BoundsKnown || !clip.Valid() || snapshot.Role == "password text" {
		return VisibleText{}, nil
	}
	text := C.atspi_accessible_get_text_iface(accessible)
	if text == nil {
		return VisibleText{}, ctx.Err()
	}
	defer C.g_object_unref(C.gpointer(text))
	source := nativeReviewText{text: text, terminal: snapshot.Role == "terminal", boundsCache: make(map[[2]int]Rectangle)}
	result, err := captureVisibleText(ctx, source, clip)
	if err != nil {
		if ctx.Err() != nil {
			return VisibleText{}, ctx.Err()
		}
		result = VisibleText{Issue: TextProviderFailure}
	}
	if result.Issue == TextProviderFailure && ctx.Err() == nil {
		// Some providers advertise Text on component-only controls and
		// containers. Verify their bounded content before allowing the
		// established accessible-name/child-content path to handle them.
		if recovered, ok := recoverReviewComponent(ctx, source, snapshot, geometry, clip); ok {
			result = recovered
		}
	}
	if result.Issue != "" {
		captureDiagnosticsFrom(ctx).textIssue(result.Issue)
	}
	if result.Known && ctx.Err() == nil {
		var nativeErr *C.GError
		offset := int(C.atspi_text_get_caret_offset(text, &nativeErr))
		if nativeErr != nil {
			C.g_error_free(nativeErr)
		} else if offset >= 0 {
			result.CaretKnown, result.CaretOffset = true, offset
		}
	}
	return result, ctx.Err()
}
