// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"errors"
	"log/slog"
	"strings"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/presentation"
	"git.stormux.org/storm/cthulhu/internal/review"
)

func tableSnapshot(role string, ancestors ...string) atspi.Snapshot {
	snapshot := atspi.Snapshot{BusName: ":1.1", Path: "/" + strings.ReplaceAll(role, " ", "_"), Role: role}
	for _, ancestor := range ancestors {
		snapshot.BrailleContext = append(snapshot.BrailleContext, atspi.Snapshot{BusName: ":1.1", Path: "/" + strings.ReplaceAll(ancestor, " ", "_"), Role: ancestor})
	}
	return snapshot
}

func TestTableKeysAreTakenOnlyInTables(t *testing.T) {
	sheet := tableSnapshot("table cell")
	sheet.LibreOffice = &atspi.LibreOfficeContext{InSpreadsheet: true, Cell: true}
	for _, test := range []struct {
		name string
		at   atspi.Snapshot
		want bool
	}{
		{"nothing", atspi.Snapshot{}, false},
		{"list row", tableSnapshot("table cell"), true},
		{"empty list", tableSnapshot("tree table"), true},
		{"Writer paragraph in a cell", tableSnapshot("paragraph", "table cell", "table", "document text"), true},
		{"Writer paragraph", tableSnapshot("paragraph", "document text", "frame"), false},
		{"button in a cell", tableSnapshot("button", "section", "table cell", "table", "document web"), true},
		{"page inside another page's cell", tableSnapshot("entry", "document web", "table cell"), false},
		{"Calc cell", sheet, false},
	} {
		if got := needsTableKeys(test.at); got != test.want {
			t.Errorf("%s: %v", test.name, got)
		}
	}
}

func TestTableCommandsHaveMovesAndDescriptions(t *testing.T) {
	seen := map[atspi.TableMove]input.Command{}
	for command, move := range tableMoves {
		if other, taken := seen[move]; taken {
			t.Errorf("%s and %s do the same", command, other)
		}
		seen[move] = command
		if documentCaretCommand(command) == 0 {
			t.Errorf("%s does nothing in browse mode", command)
		}
		if text := learnCommandDescription(command); text == "" || text == string(command) {
			t.Errorf("%s is described as %q", command, text)
		}
	}
	if len(seen) != 12 {
		t.Errorf("%d moves", len(seen))
	}
}

func TestTableSpeech(t *testing.T) {
	cell := func(name string, change func(*review.TableResult)) review.TableResult {
		table := review.TableResult{Move: atspi.TableMoveRight}
		table.Moved, table.Cell.Role, table.Cell.Name = true, "table cell", name
		table.Cell.TableRowIndex, table.Cell.TableColumnIndex = 1, 2
		if change != nil {
			change(&table)
		}
		return table
	}
	line := func(move atspi.TableMove, spreadsheet, limited bool, texts ...string) review.TableResult {
		table := review.TableResult{Move: move}
		table.Texts, table.Spreadsheet, table.Limited = texts, spreadsheet, limited
		table.Cell.TableRowIndex, table.Cell.TableColumnIndex = 1, 27
		return table
	}
	options := presentation.DefaultOptions()
	for _, test := range []struct {
		table review.TableResult
		err   error
		want  string
	}{
		{cell("Rome", nil), nil, "Rome Row 2, column 3."},
		{cell("", func(table *review.TableResult) { table.Address = "C2" }), nil, "blank C2"},
		{cell("Rome", func(table *review.TableResult) {
			table.Cell.TableColumnHeaders, table.Cell.TableRowHeaders = "City", "Ann"
			table.Cell.Checkable, table.Cell.TableColumnSpan = true, 2
		}), nil, "Ann row header City column header Rome not checked Row 2, column 3. Spans 2 columns."},
		{review.TableResult{Move: atspi.TableMoveRowStart}, nil, "Beginning of row."},
		{review.TableResult{Move: atspi.TableMoveRight}, nil, "End of row."},
		{review.TableResult{Move: atspi.TableMoveUp}, nil, "Top of column."},
		{review.TableResult{Move: atspi.TableMoveColumnBottom}, nil, "Bottom of column."},
		{line(atspi.TableRow, false, false, "Ann", "", "Rome"), nil, "Ann, blank, Rome, Row 2."},
		{line(atspi.TableColumn, false, false), nil, "blank, Column 28."},
		{line(atspi.TableColumn, true, true, "1"), nil, "1, Column AB. More cells not read."},
		{review.TableResult{}, atspi.ErrNotInTable, "Not in a table."},
		{review.TableResult{}, atspi.ErrSpreadsheetMovement, "Use the arrow keys to move between cells."},
		{review.TableResult{}, errors.New("gone"), "Table cell unavailable."},
	} {
		if got := tableSpeech(test.table, test.err, options); got.Text != test.want {
			t.Errorf("said %q, want %q", got.Text, test.want)
		}
	}
	options.Reading = &config.ReadingSettings{OnlySpeakDisplayedText: true}
	if got := tableSpeech(cell("Rome", nil), nil, options); got.Text != "Rome" {
		t.Errorf("displayed text only: %q", got.Text)
	}
}

func TestTableSourceFollowsTheCaretInsideAnEditor(t *testing.T) {
	editor, cell := tableSnapshot("entry"), tableSnapshot("table cell")
	cell.Editable = true
	state := &eventLoopState{focusedID: editor.ID()}
	state.setCurrent(editor)
	state.observeTableCaret(atspi.Event{Type: atspi.CaretEvent, Source: cell})
	if state.tableSource().ID() != cell.ID() {
		t.Fatal("the caret's cell was not used")
	}
	// Taking a key makes the window restate focus on the same editor.
	state.observeTableCaret(atspi.Event{Type: atspi.FocusedStateEvent, Detail1: 1, Source: editor})
	if state.tableSource().ID() != cell.ID() {
		t.Fatal("restated focus lost the cell")
	}
	button := tableSnapshot("button")
	state.focusedID = button.ID()
	state.setCurrent(button)
	if state.tableSource().ID() != button.ID() {
		t.Fatal("the cell outlived its editor")
	}
}

func TestWriterRepeatedFocusIsSilent(t *testing.T) {
	paragraph := tableSnapshot("paragraph", "table cell", "root pane", "frame")
	paragraph.Text = "Rome"
	root, other, changed := tableSnapshot("root pane"), tableSnapshot("heading"), paragraph
	changed.Text = "Romeo"
	for _, test := range []struct {
		name            string
		source, current atspi.Snapshot
		want            bool
	}{
		{"same paragraph", paragraph, paragraph, true},
		{"its root pane", root, paragraph, true},
		{"changed paragraph", changed, paragraph, false},
		{"another heading", other, paragraph, false},
		{"after leaving the document", paragraph, tableSnapshot("menu item"), false},
		{"nothing current", paragraph, atspi.Snapshot{}, false},
	} {
		if got := writerFocusRepeated(test.source, test.current); got != test.want {
			t.Errorf("%s: %v", test.name, got)
		}
	}
}

func TestSelectedCellSpeech(t *testing.T) {
	selection := atspi.LibreOfficeSelection{Kind: "cells", Count: 2, Complete: true, Cells: []atspi.LibreOfficeCell{{}, {Column: 1}}}
	for _, test := range []struct {
		cells atspi.SelectedCellsError
		want  string
	}{
		{atspi.SelectedCellsError{Selection: selection, Texts: []string{"Alpha", "42"}}, "Alpha, 42, Cells A1 to B1 selected."},
		{atspi.SelectedCellsError{Selection: selection}, "blank, Cells A1 to B1 selected."},
		{atspi.SelectedCellsError{Selection: atspi.LibreOfficeSelection{Kind: "cells", Count: 500}}, "500 cells selected."},
	} {
		queue := &titleProbeQueue{}
		readSelectedText(t.Context(), slog.New(slog.DiscardHandler), &fakeTextReviewer{}, &fakeTextSource{err: &test.cells}, queue)
		if len(queue.requests) != 1 || queue.requests[0].Text != test.want {
			t.Errorf("said %+v, want %q", queue.requests, test.want)
		}
	}
}
