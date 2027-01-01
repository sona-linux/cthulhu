// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/i18n"
)

// textSelection tracks only the focused text object. Its cached content is
// bounded by the native snapshot and is retired when focus changes.
type textSelection struct {
	id         atspi.ObjectID
	start, end int
	text       string
	count      int                   // above one when there are several ranges
	ranges     []atspi.TextSelection // all of them, unless there are too many
}

const selectionFragmentLimit = 120
const lineSelectionFragmentLimit = 4096

func (selection *textSelection) reset(snapshot atspi.Snapshot) {
	selection.id = snapshot.ID()
	selection.start, selection.end = snapshot.SelectionStart, snapshot.SelectionEnd
	selection.text = snapshot.SelectionText
	selection.count, selection.ranges = snapshot.SelectionCount, snapshot.Selections
}

// selectionRanges returns every selected range, in text order.
func selectionRanges(ranges []atspi.TextSelection, start, end int, text string) []atspi.TextSelection {
	if len(ranges) != 0 || end <= start {
		return ranges
	}
	return []atspi.TextSelection{{Start: start, End: end, Text: text}}
}

// selectionDifference returns the text of the parts of ranges outside others.
// Both are in text order and do not overlap.
func selectionDifference(ranges, others []atspi.TextSelection) []string {
	var parts []string
	for _, item := range ranges {
		position := item.Start
		for _, other := range others {
			if other.End <= position || other.Start >= item.End {
				continue
			}
			if other.Start > position {
				parts = append(parts, selectionSlice(item.Text, position-item.Start, other.Start-item.Start))
			}
			position = min(other.End, item.End)
		}
		if position < item.End {
			parts = append(parts, selectionSlice(item.Text, position-item.Start, item.End-item.Start))
		}
	}
	return parts
}

// changedRanges describes a change that involves several selected ranges.
func changedRanges(before, after []atspi.TextSelection, fragmentLimit int) string {
	if len(after) == 0 {
		return "selection removed"
	}
	var changes []string
	if parts := selectionDifference(before, after); len(parts) != 0 {
		changes = append(changes, selectionFragment(strings.Join(parts, " "), "unselected", fragmentLimit))
	}
	if parts := selectionDifference(after, before); len(parts) != 0 {
		changes = append(changes, selectionFragment(strings.Join(parts, " "), "selected", fragmentLimit))
	}
	return strings.Join(changes, ", ")
}

func (selection *textSelection) changed(snapshot atspi.Snapshot) string {
	return selection.changedWithLimit(snapshot, selectionFragmentLimit)
}

func (selection *textSelection) changedWithLimit(snapshot atspi.Snapshot, fragmentLimit int) string {
	start, end := snapshot.SelectionStart, snapshot.SelectionEnd
	if selection.id != snapshot.ID() {
		selection.reset(snapshot)
		return ""
	}
	oldStart, oldEnd, oldText := selection.start, selection.end, selection.text
	oldCount, oldRanges := selection.count, selection.ranges
	selection.reset(snapshot)
	if snapshot.SelectionCount > 1 && (len(snapshot.Selections) == 0 || oldCount > 1 && len(oldRanges) == 0) {
		// Too many to compare: their number is the useful part.
		if snapshot.SelectionCount == oldCount {
			return ""
		}
		return i18n.NFormat("{0} selection", "{0} selections", snapshot.SelectionCount, strconv.Itoa(snapshot.SelectionCount))
	}
	if len(oldRanges) != 0 || len(snapshot.Selections) != 0 {
		return changedRanges(selectionRanges(oldRanges, oldStart, oldEnd, oldText),
			selectionRanges(snapshot.Selections, start, end, snapshot.SelectionText), fragmentLimit)
	}
	if start == oldStart && end == oldEnd && oldText == snapshot.SelectionText {
		return ""
	}
	if end <= start {
		if oldEnd > oldStart {
			return "selection removed"
		}
		return ""
	}
	if oldEnd <= oldStart {
		return selectionFragment(snapshot.SelectionText, "selected", fragmentLimit)
	}
	var changes []string
	if start > oldStart {
		changes = append(changes, selectionFragment(selectionSlice(oldText, 0, min(oldEnd, start)-oldStart), "unselected", fragmentLimit))
	}
	if end < oldEnd {
		changes = append(changes, selectionFragment(selectionSlice(oldText, max(oldStart, end)-oldStart, oldEnd-oldStart), "unselected", fragmentLimit))
	}
	if start < oldStart {
		changes = append(changes, selectionFragment(selectionSlice(snapshot.SelectionText, 0, min(end, oldStart)-start), "selected", fragmentLimit))
	}
	if end > oldEnd {
		changes = append(changes, selectionFragment(selectionSlice(snapshot.SelectionText, max(start, oldEnd)-start, end-start), "selected", fragmentLimit))
	}
	if len(changes) == 0 {
		return "selection changed"
	}
	return strings.Join(changes, ", ")
}

func selectionSlice(value string, start, end int) string {
	runes := []rune(value)
	if start < 0 || end > len(runes) || start >= end {
		return ""
	}
	return string(runes[start:end])
}

func selectionFragment(value, change string, limit int) string {
	if utf8.RuneCountInString(value) > limit {
		return change
	}
	value = strings.Join(strings.Fields(value), " ")
	if value == "" {
		return change
	}
	return value + " " + change
}
