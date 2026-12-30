// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"context"
	"errors"
	"slices"
	"time"
)

var (
	// ErrNotInTable means the focus has no table cell around it.
	ErrNotInTable = errors.New("not in a table")
	// ErrTableUnavailable means the table reports no usable cell positions.
	ErrTableUnavailable = errors.New("table cells unavailable")
	// ErrSpreadsheetMovement means a sheet's own keys move between cells.
	ErrSpreadsheetMovement = errors.New("spreadsheet moves its own cells")
)

// TableMove is one table reading command outside browse mode.
type TableMove uint8

const (
	TableMoveLeft TableMove = iota + 1
	TableMoveRight
	TableMoveUp
	TableMoveDown
	TableMoveFirst
	TableMoveLast
	TableMoveRowStart
	TableMoveRowEnd
	TableMoveColumnTop
	TableMoveColumnBottom
	TableRow
	TableColumn
)

// Reads reports commands which speak a whole row or column without moving.
func (move TableMove) Reads() bool { return move == TableRow || move == TableColumn }

const (
	// A row or column reading, and a search across missing cells, stay short
	// enough that the accessibility thread keeps up with ordinary events.
	maxTableRowCells    = 64
	maxTableColumnCells = 100
	maxTableHoles       = 64
	// Writer can first send hundreds of menu events.
	tableEchoLifetime = 3 * time.Second
)

// TableCell is copied metadata for the cell a command reached.
type TableCell struct {
	// Cell carries the displayed text as its name. Its headers are present
	// only when they differ from the previous cell's.
	Cell Snapshot
	// Address is the application's own cell name, such as B2, or empty.
	Address string
	// Moved is false at an edge of the table, and for row and column reading.
	Moved bool
	// CaretMoved means the application's caret followed into the cell.
	CaretMoved bool
	// Texts holds one entry per cell of a row or column reading. Limited
	// means cells were left out.
	Texts       []string
	Limited     bool
	Spreadsheet bool
}

// tablePlace is a cell's own position, which can span several rows or columns.
type tablePlace struct{ row, column, rowSpan, columnSpan int }

func (place tablePlace) covers(row, column int) bool {
	return row >= place.row && row < place.row+max(1, place.rowSpan) &&
		column >= place.column && column < place.column+max(1, place.columnSpan)
}

// tableGrid answers single cell queries. A missing or hidden cell reports false.
type tableGrid interface {
	size() (rows, columns int)
	at(row, column int) (tablePlace, bool)
}

// findTableMove returns the coordinates of the next real cell. row and column
// can lie anywhere inside a spanning cell, so reversing direction returns to
// the user's own column or row. It reports false at an edge of the table.
func findTableMove(ctx context.Context, grid tableGrid, current tablePlace, row, column int, move TableMove) (int, int, bool, error) {
	rows, columns := grid.size()
	if rows <= 0 || columns <= 0 {
		return row, column, false, ErrTableUnavailable
	}
	stepRow, stepColumn := 0, 0
	nextRow, nextColumn := row, column
	switch move {
	case TableMoveLeft:
		stepColumn, nextColumn = -1, current.column-1
	case TableMoveRight:
		stepColumn, nextColumn = 1, current.column+max(1, current.columnSpan)
	case TableMoveUp:
		stepRow, nextRow = -1, current.row-1
	case TableMoveDown:
		stepRow, nextRow = 1, current.row+max(1, current.rowSpan)
	case TableMoveFirst:
		stepColumn, nextRow, nextColumn = 1, 0, 0
	case TableMoveLast:
		stepColumn, nextRow, nextColumn = -1, rows-1, columns-1
	case TableMoveRowStart:
		stepColumn, nextColumn = 1, 0
	case TableMoveRowEnd:
		stepColumn, nextColumn = -1, columns-1
	case TableMoveColumnTop:
		stepRow, nextRow = 1, 0
	case TableMoveColumnBottom:
		stepRow, nextRow = -1, rows-1
	default:
		return row, column, false, ErrTableUnavailable
	}
	for range maxTableHoles {
		if err := ctx.Err(); err != nil {
			return row, column, false, err
		}
		if nextRow < 0 || nextRow >= rows || nextColumn < 0 || nextColumn >= columns {
			return row, column, false, nil
		}
		if place, ok := grid.at(nextRow, nextColumn); ok {
			if place == current {
				// The outermost cell of a line is already current.
				return row, column, false, nil
			}
			return nextRow, nextColumn, true, nil
		}
		nextRow, nextColumn = nextRow+stepRow, nextColumn+stepColumn
	}
	return row, column, false, ErrTableUnavailable
}

// visitTableLine visits the cells of one row or column in reading order, each
// once however far it spans. A line too long to read whole starts at the current
// cell. It reports whether cells were left out.
func visitTableLine(ctx context.Context, grid tableGrid, row, column int, vertical bool, visit func()) (bool, error) {
	rows, columns := grid.size()
	if rows <= 0 || columns <= 0 {
		return false, ErrTableUnavailable
	}
	start, end, limit := 0, columns, maxTableRowCells
	if vertical {
		end, limit = rows, maxTableColumnCells
	}
	if end > limit {
		start = column
		if vertical {
			start = row
		}
	}
	previous, known := tablePlace{}, false
	for index := start; index < min(end, start+limit); index++ {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		cellRow, cellColumn := row, index
		if vertical {
			cellRow, cellColumn = index, column
		}
		place, ok := grid.at(cellRow, cellColumn)
		if !ok || known && place == previous {
			continue
		}
		previous, known = place, true
		visit()
	}
	return start > 0 || end > start+limit, nil
}

// filledRange extends from one index to the nearest blank on each side, as
// Ctrl+arrow does in a spreadsheet. It never reads more than limit cells.
func filledRange(ctx context.Context, index, end, limit int, text func(int) string) (first int, texts []string, limited bool, err error) {
	texts = []string{text(index)}
	first = index
	if texts[0] == "" {
		return first, texts, false, nil
	}
	for first > 0 {
		if err := ctx.Err(); err != nil {
			return first, nil, false, err
		}
		value := text(first - 1)
		if value == "" {
			break
		}
		if len(texts) == limit {
			return first, texts, true, nil
		}
		first--
		texts = append([]string{value}, texts...)
	}
	for next := first + len(texts); next < end; next++ {
		if err := ctx.Err(); err != nil {
			return first, nil, false, err
		}
		value := text(next)
		if value == "" {
			break
		}
		if len(texts) == limit {
			return first, texts, true, nil
		}
		texts = append(texts, value)
	}
	return first, texts, false, nil
}

// tableEcho recognizes the focus and caret events caused by moving the
// application's caret into a cell the reader has already spoken. Their order
// varies, because taking a key can briefly deactivate the window, and either
// can be reported by the cell or by the text inside it. Each is expected once.
type tableEcho struct {
	objects      []ObjectID
	until        time.Time
	caret, focus bool // already seen
}

func (echo *tableEcho) matches(event Event, now time.Time) bool {
	if len(echo.objects) == 0 {
		return false
	}
	if now.After(echo.until) {
		*echo = tableEcho{}
		return false
	}
	if !slices.Contains(echo.objects, event.Source.ID()) {
		return false
	}
	switch {
	case event.Type == CaretEvent && event.Detail1 == 0 && !echo.caret:
		echo.caret = true
	case (event.Type == FocusEvent || event.Type == FocusedStateEvent && event.Detail1 != 0) && !echo.focus:
		echo.focus = true
	case event.Type == CaretEvent && event.Detail1 >= 0:
		*echo = tableEcho{} // The user moved on within the cell.
		return false
	default:
		return false
	}
	return true
}
