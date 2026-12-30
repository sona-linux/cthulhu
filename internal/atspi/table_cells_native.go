// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

/*
#include "adapter_native.h"
*/
import "C"

import (
	"context"
	"strings"
	"time"
)

// nativeTableCursor is the cell reached by the last table command. revision is
// the reader's focus revision it belongs to: after any other focus change, a
// command starts again from the focused cell. The GLib thread owns it.
type nativeTableCursor struct {
	revision    uint64
	cell        ObjectID
	source      *C.AtspiAccessible
	row, column int
}

func (adapter *Adapter) clearNativeTable() {
	if adapter.nativeTable.source != nil {
		C.g_object_unref(C.gpointer(adapter.nativeTable.source))
	}
	adapter.nativeTable = nativeTableCursor{}
}

// ReadTable moves to or reads cells of the table around focus. It asks for
// single cells and never walks a table. The same revision continues from the
// cell last reached, and a new one starts from focus.
func (adapter *Adapter) ReadTable(ctx context.Context, focus ObjectID, revision uint64, move TableMove) (TableCell, error) {
	result, err := adapter.documentOperation(ctx, treeCaptureRequest{readTable: move, tableRevision: revision, reviewFocus: focus})
	return result.table, err
}

// nativeTableGrid keeps the most recent cell so its text can be read without
// asking for it again.
type nativeTableGrid struct {
	table         *C.AtspiTable
	accessible    *C.AtspiAccessible
	rows, columns int
	gui           bool
	cell          *C.AtspiAccessible
}

func (grid *nativeTableGrid) size() (int, int) { return grid.rows, grid.columns }

func (grid *nativeTableGrid) release() {
	for _, source := range []*C.AtspiAccessible{grid.cell, grid.accessible} {
		if source != nil {
			C.g_object_unref(C.gpointer(source))
		}
	}
	if grid.table != nil {
		C.g_object_unref(C.gpointer(grid.table))
	}
	*grid = nativeTableGrid{}
}

func (grid *nativeTableGrid) at(row, column int) (tablePlace, bool) {
	cell := C.atspi_table_get_accessible_at(grid.table, C.gint(row), C.gint(column), nil)
	if cell == nil {
		return tablePlace{}, false
	}
	if C.atspi_accessible_get_role(cell, nil) == C.ATSPI_ROLE_INVALID || grid.gui && hiddenTableColumn(cell) {
		C.g_object_unref(C.gpointer(cell))
		return tablePlace{}, false
	}
	if grid.cell != nil {
		C.g_object_unref(C.gpointer(grid.cell))
	}
	grid.cell = cell
	place, ok := nativeTablePlace(cell)
	if !ok || !place.covers(row, column) {
		place = tablePlace{row: row, column: column, rowSpan: 1, columnSpan: 1}
	}
	return place, true
}

// Qt keeps hidden columns in its table interface with an empty rectangle.
// Cells which are merely scrolled out of view keep their size.
func hiddenTableColumn(cell *C.AtspiAccessible) bool {
	component := C.atspi_accessible_get_component_iface(cell)
	if component == nil {
		return false
	}
	defer C.g_object_unref(C.gpointer(component))
	size := C.atspi_component_get_size(component, nil)
	if size == nil {
		return false
	}
	defer C.g_free(C.gpointer(size))
	return size.x <= 0
}

func nativeTablePlace(source *C.AtspiAccessible) (tablePlace, bool) {
	cell := C.atspi_accessible_get_table_cell(source)
	if cell == nil {
		return tablePlace{}, false
	}
	defer C.g_object_unref(C.gpointer(cell))
	var row, column C.gint
	if C.atspi_table_cell_get_position(cell, &row, &column, nil) == 0 || row < 0 || column < 0 {
		return tablePlace{}, false
	}
	return tablePlace{row: int(row), column: int(column),
		rowSpan:    max(1, int(C.atspi_table_cell_get_row_span(cell, nil))),
		columnSpan: max(1, int(C.atspi_table_cell_get_column_span(cell, nil)))}, true
}

func nativeTableCellRole(role C.AtspiRole) bool {
	switch role {
	case C.ATSPI_ROLE_TABLE_CELL, C.ATSPI_ROLE_ROW_HEADER, C.ATSPI_ROLE_COLUMN_HEADER,
		C.ATSPI_ROLE_TABLE_ROW_HEADER, C.ATSPI_ROLE_TABLE_COLUMN_HEADER:
		return true
	}
	return false
}

// nativeTableCell finds the cell around source. GTK nests a cell for each
// renderer inside the real one, so the outermost of nested cells wins. The
// caller owns the result.
func nativeTableCell(source *C.AtspiAccessible) *C.AtspiAccessible {
	current := (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(source)))
	var cell *C.AtspiAccessible
	for depth := 0; current != nil && depth < 32; depth++ {
		role := C.atspi_accessible_get_role(current, nil)
		if nativeTableCellRole(role) {
			if cell != nil {
				C.g_object_unref(C.gpointer(cell))
			}
			cell = (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(current)))
		} else if cell != nil || role == C.ATSPI_ROLE_DOCUMENT_WEB || role == C.ATSPI_ROLE_DOCUMENT_FRAME ||
			role == C.ATSPI_ROLE_DOCUMENT_TEXT || role == C.ATSPI_ROLE_FRAME || role == C.ATSPI_ROLE_APPLICATION {
			break
		}
		parent := C.atspi_accessible_get_parent(current, nil)
		C.g_object_unref(C.gpointer(current))
		current = parent
	}
	if current != nil {
		C.g_object_unref(C.gpointer(current))
	}
	return cell
}

func nativeTableContainer(source *C.AtspiAccessible) bool {
	role := C.atspi_accessible_get_role(source, nil)
	return role == C.ATSPI_ROLE_TABLE || role == C.ATSPI_ROLE_TREE_TABLE
}

// openNativeTable resolves the table and position of cell. Toolkits without the
// cell interface still map a table's children to rows and columns.
func openNativeTable(cell *C.AtspiAccessible) (nativeTableGrid, tablePlace, error) {
	grid := nativeTableGrid{}
	place, known := nativeTablePlace(cell)
	if known {
		if item := C.atspi_accessible_get_table_cell(cell); item != nil {
			grid.accessible = C.atspi_table_cell_get_table(item, nil)
			C.g_object_unref(C.gpointer(item))
		}
	}
	if grid.accessible == nil {
		if parent := C.atspi_accessible_get_parent(cell, nil); parent != nil {
			if !nativeTableContainer(parent) {
				C.g_object_unref(C.gpointer(parent))
				return grid, place, ErrTableUnavailable
			}
			grid.accessible = parent
		}
	}
	if err := grid.open(); err != nil {
		return grid, place, err
	}
	if !known {
		index := C.atspi_accessible_get_index_in_parent(cell, nil)
		place = tablePlace{row: int(C.atspi_table_get_row_at_index(grid.table, index, nil)),
			column: int(C.atspi_table_get_column_at_index(grid.table, index, nil)), rowSpan: 1, columnSpan: 1}
		if place.row < 0 || place.column < 0 {
			grid.release()
			return grid, place, ErrTableUnavailable
		}
	}
	return grid, place, nil
}

func (grid *nativeTableGrid) open() error {
	if grid.accessible == nil {
		return ErrTableUnavailable
	}
	grid.table = C.atspi_accessible_get_table_iface(grid.accessible)
	if grid.table == nil {
		grid.release()
		return ErrTableUnavailable
	}
	grid.rows = int(C.atspi_table_get_n_rows(grid.table, nil))
	grid.columns = int(C.atspi_table_get_n_columns(grid.table, nil))
	document := C.cthulhu_document_ancestor(grid.accessible)
	grid.gui = document == nil
	if document != nil {
		C.g_object_unref(C.gpointer(document))
	}
	return nil
}

func nativeSpreadsheetTable(table *C.AtspiAccessible) bool {
	parent := C.atspi_accessible_get_parent(table, nil)
	if parent == nil {
		return false
	}
	defer C.g_object_unref(C.gpointer(parent))
	return C.atspi_accessible_get_role(parent, nil) == C.ATSPI_ROLE_DOCUMENT_SPREADSHEET
}

func (adapter *Adapter) readNativeTable(ctx context.Context, focus ObjectID, revision uint64, move TableMove) (TableCell, error) {
	if err := ctx.Err(); err != nil {
		return TableCell{}, err
	}
	source, _, err := adapter.nativeActionSource(focus)
	if err != nil {
		return TableCell{}, err
	}
	var grid nativeTableGrid
	var place tablePlace
	var currentID ObjectID
	entering := false
	cell := nativeTableCell(source)
	if cell == nil {
		if !nativeTableContainer(source) {
			return TableCell{}, ErrNotInTable
		}
		// Focus is on a table with nothing selected. The first command lands
		// on its first cell.
		grid.accessible = (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(source)))
		if err := grid.open(); err != nil {
			return TableCell{}, err
		}
		entering = true
	} else {
		focusedID := nativeObjectID(cell)
		if adapter.nativeTable.source != nil && adapter.nativeTable.revision == revision {
			C.g_object_unref(C.gpointer(cell))
			cell = (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(adapter.nativeTable.source)))
		}
		currentID = nativeObjectID(cell)
		grid, place, err = openNativeTable(cell)
		if err != nil && currentID != focusedID {
			// The remembered cell is gone. Start again from the focus.
			C.g_object_unref(C.gpointer(cell))
			cell = nativeTableCell(source)
			if cell == nil {
				return TableCell{}, ErrNotInTable
			}
			currentID = focusedID
			grid, place, err = openNativeTable(cell)
		}
		defer C.g_object_unref(C.gpointer(cell))
		if err != nil {
			return TableCell{}, err
		}
	}
	defer grid.release()
	row, column := place.row, place.column
	if saved := adapter.nativeTable; currentID.Valid() && saved.cell == currentID && place.covers(saved.row, saved.column) {
		row, column = saved.row, saved.column
	}
	if nativeSpreadsheetTable(grid.accessible) {
		if !move.Reads() {
			return TableCell{}, ErrSpreadsheetMovement
		}
		return readSpreadsheetLine(ctx, &grid, row, column, move)
	}
	office := IsLibreOfficeProcess(adapter.applicationProcess(grid.accessible))
	grid.gui = grid.gui && !office
	if move.Reads() {
		result := TableCell{}
		result.Cell.TableRowIndex, result.Cell.TableColumnIndex = row, column
		result.Limited, err = visitTableLine(ctx, &grid, row, column, move == TableColumn, func() {
			result.Texts = append(result.Texts, nativeTableCellText(grid.cell, office))
		})
		return result, err
	}
	moved := false
	if entering {
		if move != TableMoveLast {
			move = TableMoveFirst
		}
		place = tablePlace{row: -1, column: -1}
	}
	row, column, moved, err = findTableMove(ctx, &grid, place, row, column, move)
	if err != nil {
		return TableCell{}, err
	}
	if !moved {
		return TableCell{}, nil
	}
	if _, ok := grid.at(row, column); !ok {
		return TableCell{}, ErrTableUnavailable
	}
	result := TableCell{Moved: true, Cell: snapshotFromNative(grid.cell)}
	if office {
		// Writer names each cell by its address.
		result.Address = result.Cell.Name
	}
	result.Cell.Role = "table cell"
	result.Cell.Name, result.Cell.Text = nativeTableCellText(grid.cell, office), ""
	target, _ := nativeTablePlace(grid.cell)
	result.Cell.TableRowIndex, result.Cell.TableColumnIndex = row, column
	result.Cell.TableRowSpan, result.Cell.TableColumnSpan = target.rowSpan, target.columnSpan
	result.Cell.TableRowCount, result.Cell.TableColumnCount = grid.rows, grid.columns
	result.Cell.TablePositionKnown, result.Cell.GUITable = true, grid.gui
	if entering || column != place.column {
		result.Cell.TableColumnHeaders = grid.header(false, column)
	}
	if entering || row != place.row {
		result.Cell.TableRowHeaders = grid.header(true, row)
	}
	adapter.clearNativeTable()
	adapter.nativeTable = nativeTableCursor{revision: revision, cell: nativeObjectID(grid.cell), row: row, column: column,
		source: (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(grid.cell)))}
	if !grid.gui && nativeEditable(source) && !nativeEntryRole(source) {
		result.CaretMoved = adapter.moveTableCaret(grid.cell)
	}
	return result, ctx.Err()
}

func nativeEntryRole(source *C.AtspiAccessible) bool {
	role := C.atspi_accessible_get_role(source, nil)
	return role == C.ATSPI_ROLE_ENTRY || role == C.ATSPI_ROLE_PASSWORD_TEXT || role == C.ATSPI_ROLE_SPIN_BUTTON
}

// header returns the heading of a row or column, unless the current cell is
// that heading.
func (grid *nativeTableGrid) header(row bool, index int) string {
	var source *C.AtspiAccessible
	if row {
		source = C.atspi_table_get_row_header(grid.table, C.gint(index), nil)
	} else {
		source = C.atspi_table_get_column_header(grid.table, C.gint(index), nil)
	}
	if source == nil {
		return ""
	}
	defer C.g_object_unref(C.gpointer(source))
	if nativeObjectID(source) == nativeObjectID(grid.cell) {
		return ""
	}
	return nativeTableCellText(source, false)
}

// moveTableCaret puts the application's caret at the start of an editable cell,
// so typing goes where the reader is.
func (adapter *Adapter) moveTableCaret(cell *C.AtspiAccessible) bool {
	target := (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(cell)))
	defer func() { C.g_object_unref(C.gpointer(target)) }()
	objects := []ObjectID{nativeObjectID(target)}
	for depth := 0; depth < 8; depth++ {
		child := C.atspi_accessible_get_child_at_index(target, 0, nil)
		if child == nil {
			break
		}
		text := C.atspi_accessible_get_text_iface(child)
		if text == nil || !nativeEditable(child) || nativeEntryRole(child) {
			if text != nil {
				C.g_object_unref(C.gpointer(text))
			}
			C.g_object_unref(C.gpointer(child))
			break
		}
		C.g_object_unref(C.gpointer(text))
		C.g_object_unref(C.gpointer(target))
		target = child
		objects = append(objects, nativeObjectID(target))
	}
	if !nativeEditable(target) || nativeEntryRole(target) {
		return false
	}
	text := C.atspi_accessible_get_text_iface(target)
	if text == nil {
		return false
	}
	defer C.g_object_unref(C.gpointer(text))
	adapter.tableEcho = tableEcho{objects: objects, until: time.Now().Add(tableEchoLifetime)}
	if C.atspi_text_set_caret_offset(text, 0, nil) == 0 {
		adapter.tableEcho = tableEcho{}
		return false
	}
	return true
}

// nativeTableCellText joins the displayed text of a cell and its contents. An
// Office cell's own name is its address, so only its contents count.
func nativeTableCellText(cell *C.AtspiAccessible, office bool) string {
	remaining := 48
	var parts []string
	collectNativeCellText(cell, office, 0, &remaining, &parts)
	return sanitizeSnapshotField(strings.Join(parts, " "))
}

func collectNativeCellText(source *C.AtspiAccessible, contentsOnly bool, depth int, remaining *int, parts *[]string) {
	if *remaining == 0 || depth > 8 {
		return
	}
	*remaining--
	if !contentsOnly {
		C.atspi_accessible_clear_cache_single(source)
		name := C.atspi_accessible_get_name(source, nil)
		value := strings.TrimSpace(C.GoString(name))
		C.g_free(C.gpointer(name))
		if value != "" {
			*parts = append(*parts, value)
			return
		}
	}
	if C.atspi_accessible_get_role(source, nil) == C.ATSPI_ROLE_PASSWORD_TEXT {
		return
	}
	if text := C.atspi_accessible_get_text_iface(source); text != nil {
		length := max(0, min(int(C.atspi_text_get_character_count(text, nil)), maxSnapshotFieldLength))
		content := C.atspi_text_get_text(text, 0, C.gint(length), nil)
		value := C.GoString(content)
		C.g_free(C.gpointer(content))
		C.g_object_unref(C.gpointer(text))
		if !strings.Contains(value, "\ufffc") {
			if value = strings.TrimSpace(value); value != "" {
				*parts = append(*parts, value)
				return
			}
		}
	}
	count := int(C.atspi_accessible_get_child_count(source, nil))
	for index := 0; index < count && *remaining > 0; index++ {
		child := C.atspi_accessible_get_child_at_index(source, C.gint(index), nil)
		if child == nil {
			continue
		}
		collectNativeCellText(child, false, depth+1, remaining, parts)
		C.g_object_unref(C.gpointer(child))
	}
}

// readSpreadsheetLine reads the filled cells around the current one. A sheet
// has thousands of columns and a million rows, so blanks end the reading.
func readSpreadsheetLine(ctx context.Context, grid *nativeTableGrid, row, column int, move TableMove) (TableCell, error) {
	index, end, limit := column, grid.columns, maxTableRowCells
	text := func(position int) string { return libreOfficeHeaderText(grid.table, row, position) }
	if move == TableColumn {
		index, end, limit = row, grid.rows, maxTableColumnCells
		text = func(position int) string { return libreOfficeHeaderText(grid.table, position, column) }
	}
	_, texts, limited, err := filledRange(ctx, index, end, limit, text)
	if err != nil {
		return TableCell{}, err
	}
	result := TableCell{Texts: texts, Limited: limited, Spreadsheet: true}
	result.Cell.TableRowIndex, result.Cell.TableColumnIndex = row, column
	return result, nil
}
