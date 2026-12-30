// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// fakeTable is drawn with one letter per position. A repeated letter spans, and
// a dot has no cell.
type fakeTable []string

func (table fakeTable) size() (int, int) {
	if len(table) == 0 {
		return 0, 0
	}
	return len(table), len(table[0])
}

func (table fakeTable) at(row, column int) (tablePlace, bool) {
	letter := table[row][column]
	if letter == '.' {
		return tablePlace{}, false
	}
	first, last := [2]int{len(table), len(table[0])}, [2]int{-1, -1}
	for r := range table {
		for c := range table[r] {
			if table[r][c] == letter {
				first[0], first[1] = min(first[0], r), min(first[1], c)
				last[0], last[1] = max(last[0], r), max(last[1], c)
			}
		}
	}
	return tablePlace{first[0], first[1], last[0] - first[0] + 1, last[1] - first[1] + 1}, true
}

func TestTableMovesThroughSpansAndMissingCells(t *testing.T) {
	table := fakeTable{"abc", "ddf", "g.i", ".kl"}
	row, column := 0, 1
	for index, step := range []struct {
		move  TableMove
		want  byte
		moved bool
	}{
		{TableMoveDown, 'd', true}, {TableMoveUp, 'b', true}, // Column 2 survives the wide cell.
		{TableMoveDown, 'd', true}, {TableMoveDown, 'k', true}, // The hole below it is skipped.
		{TableMoveLeft, 'k', false}, {TableMoveRowStart, 'k', false},
		{TableMoveRight, 'l', true}, {TableMoveRight, 'l', false}, {TableMoveDown, 'l', false},
		{TableMoveColumnTop, 'c', true}, {TableMoveColumnTop, 'c', false}, {TableMoveUp, 'c', false},
		{TableMoveRowStart, 'a', true}, {TableMoveFirst, 'a', false}, {TableMoveRowEnd, 'c', true},
		{TableMoveColumnBottom, 'l', true}, {TableMoveFirst, 'a', true}, {TableMoveColumnBottom, 'g', true},
		{TableMoveRight, 'i', true}, {TableMoveLast, 'l', true},
	} {
		current, _ := table.at(row, column)
		nextRow, nextColumn, moved, err := findTableMove(t.Context(), table, current, row, column, step.move)
		if err != nil || moved != step.moved || table[nextRow][nextColumn] != step.want {
			t.Fatalf("step %d, move %d: row %d column %d moved %v: %v", index, step.move, nextRow, nextColumn, moved, err)
		}
		row, column = nextRow, nextColumn
	}
	if _, _, _, err := findTableMove(t.Context(), fakeTable{}, tablePlace{}, 0, 0, TableMoveRight); !errors.Is(err, ErrTableUnavailable) {
		t.Errorf("empty table: %v", err)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, _, err := findTableMove(canceled, table, tablePlace{}, 0, 0, TableMoveRight); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled move: %v", err)
	}
}

type longTable struct{ rows, columns, asked int }

func (table *longTable) size() (int, int) { return table.rows, table.columns }
func (table *longTable) at(row, column int) (tablePlace, bool) {
	table.asked++
	return tablePlace{row, column, 1, 1}, true
}

func TestTableLinesVisitEachCellOnceWithinTheLimit(t *testing.T) {
	visits := 0
	limited, err := visitTableLine(t.Context(), fakeTable{"aab.c"}, 0, 0, false, func() { visits++ })
	if err != nil || limited || visits != 3 {
		t.Errorf("row: %d cells, limited %v, %v", visits, limited, err)
	}
	table, visits := &longTable{rows: 1 << 20, columns: 2}, 0
	limited, err = visitTableLine(t.Context(), table, 500, 1, true, func() { visits++ })
	if err != nil || !limited || visits != maxTableColumnCells || table.asked != visits {
		t.Errorf("long column: %d cells, asked for %d, limited %v, %v", visits, table.asked, limited, err)
	}
}

func TestFilledRangeStopsAtBlanks(t *testing.T) {
	sheet := []string{"far", "", "a", "b", "c", "", "far"}
	asked := 0
	text := func(index int) string { asked++; return sheet[index] }
	for _, test := range []struct {
		index, limit, first int
		texts               []string
		limited             bool
	}{
		{3, 64, 2, []string{"a", "b", "c"}, false},
		{0, 64, 0, []string{"far"}, false},
		{1, 64, 1, []string{""}, false},
		{3, 2, 2, []string{"a", "b"}, true},
	} {
		first, texts, limited, err := filledRange(t.Context(), test.index, len(sheet), test.limit, text)
		if err != nil || first != test.first || !slices.Equal(texts, test.texts) || limited != test.limited {
			t.Errorf("from %d: %d %q %v %v", test.index, first, texts, limited, err)
		}
	}
	if asked > 16 {
		t.Errorf("read %d cells", asked)
	}
}

func TestTableEchoCoversOnlyTheReadersOwnCaretMove(t *testing.T) {
	cell, text := ObjectID{BusName: ":1.1", Path: "/cell"}, ObjectID{BusName: ":1.1", Path: "/text"}
	now := time.Now()
	event := func(kind string, id ObjectID, detail int) Event {
		return Event{Type: kind, Detail1: detail, Source: Snapshot{BusName: id.BusName, Path: id.Path}}
	}
	fresh := func() *tableEcho {
		return &tableEcho{objects: []ObjectID{cell, text}, until: now.Add(time.Second)}
	}
	old := ObjectID{BusName: ":1.1", Path: "/old"}
	for name, order := range map[string][]Event{
		"focus first": {event(CaretEvent, old, -1), event(FocusedStateEvent, old, 0), event(FocusedStateEvent, text, 1), event(CaretEvent, text, 0)},
		"caret first": {event(CaretEvent, old, -1), event(CaretEvent, text, 0), event(FocusedStateEvent, old, 0), event(FocusedStateEvent, text, 1)},
	} {
		echo := fresh()
		for _, item := range order {
			own := item.Source.ID() == text
			if got := echo.matches(item, now); got != own {
				t.Errorf("%s: %s from %s: %v", name, item.Type, item.Source.Path, got)
			}
		}
		if echo.matches(event(CaretEvent, text, 0), now) {
			t.Errorf("%s: a second caret event was taken for the echo", name)
		}
	}
	echo := fresh()
	if echo.matches(event(CaretEvent, text, 1), now) || echo.matches(event(CaretEvent, text, 0), now) {
		t.Error("the user's own movement was hidden")
	}
	if fresh().matches(event(CaretEvent, cell, 0), now.Add(2*time.Second)) {
		t.Error("the echo never expired")
	}
	if !fresh().matches(event(CaretEvent, cell, 0), now) {
		t.Error("a caret reported by the cell itself was missed")
	}
}
