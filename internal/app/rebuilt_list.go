// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"regexp"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

// A program can rebuild a list while it has focus. FastSMRW does for each new
// post and timeline switch. The focused row then dies, and the list selects a
// new one without reporting focus again. Whether the death arrives before that
// selection varies, and the selection alone did not belong to any focus.

// presentedRow is the list row last presented, and the input it followed.
type presentedRow struct {
	container atspi.ObjectID
	row       atspi.Snapshot
	input     uint64
}

// retireRow keeps the list of a dead focused row through clearOwnedFocus.
// Any later loss of focus forgets it again.
func (state *eventLoopState) retireRow(clearOwnedFocus func()) {
	lost := state.shownRow
	if lost.container != state.managedContainerID {
		lost = presentedRow{container: state.managedContainerID}
	}
	clearOwnedFocus()
	state.lostRow = lost
}

// followRebuiltList gives focus to the new row of the list which lost it. The
// row must claim focus: a list elsewhere in the window also selects rows.
func (state *eventLoopState) followRebuiltList(event atspi.Event, container atspi.ObjectID) bool {
	if state.focusedID.Valid() || !event.Source.Focused || !container.Valid() || container != state.lostRow.container {
		return false
	}
	state.focusedID = event.Source.ID()
	state.owner.focus = event.Source.ID()
	state.shownRow = state.lostRow
	state.lostRow = presentedRow{}
	return true
}

// showRow records row as presented. It reports whether row only replaces the
// last one in a rebuilt list: another object which reads the same, with no key
// pressed since. Zero input means that keys are not being observed.
func (state *eventLoopState) showRow(container atspi.ObjectID, row atspi.Snapshot, input uint64) bool {
	last := state.shownRow
	state.shownRow = presentedRow{container: container, row: row, input: input}
	return input != 0 && input == last.input && container == last.container &&
		row.ID() != last.row.ID() && row.Role == last.row.Role &&
		row.Selected == last.row.Selected && row.Expanded == last.row.Expanded && row.Checked == last.row.Checked &&
		withoutAge(row.Name) == withoutAge(last.row.Name) && withoutAge(row.TableRowText) == withoutAge(last.row.TableRowText)
}

var spokenAge = regexp.MustCompile(`\b(?:just now|\d+ (?:second|minute|hour|day|week|month|year)s? ago)\b`)

// withoutAge ignores the age of a post, which changes with every refresh.
func withoutAge(text string) string {
	return spokenAge.ReplaceAllLiteralString(text, "ago")
}
