// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"fmt"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

const tableReadTimeout = 2 * time.Second

// TableResult is the answer to a table command outside browse mode.
type TableResult struct {
	atspi.TableCell
	Move atspi.TableMove
	// Revision identifies the focus the command started from.
	Revision uint64
}

type tableReader interface {
	ReadTable(context.Context, atspi.ObjectID, uint64, atspi.TableMove) (atspi.TableCell, error)
}

// SetTableFocus gives table commands the object the reader considers current.
// A list can move its current row while focus stays on the list itself.
func (worker *Worker) SetTableFocus(focus atspi.ObjectID) {
	worker.stateMutex.Lock()
	defer worker.stateMutex.Unlock()
	if focus != worker.tableFocus {
		worker.tableFocus = focus
		worker.tableRevision++
	}
}

func (worker *Worker) currentTableFocus() (atspi.ObjectID, uint64) {
	worker.stateMutex.Lock()
	defer worker.stateMutex.Unlock()
	return worker.tableFocus, worker.tableRevision
}

// CurrentTableResult reports whether a result still belongs to the focus.
func (worker *Worker) CurrentTableResult(result TableResult) bool {
	_, revision := worker.currentTableFocus()
	return result.Revision == revision
}

// ReadTableFrom queues a cell movement, or the reading of a row or column, in
// the table around the current focus. It keeps its order with other commands.
func (worker *Worker) ReadTableFrom(input CommandInput, move atspi.TableMove) error {
	if move < atspi.TableMoveLeft || move > atspi.TableColumn {
		return fmt.Errorf("invalid table command: %d", move)
	}
	// Like every stamped command, it belongs to the focus at the key press.
	query := request{table: move, inputTime: worker.stampCommand(input), documentEpoch: worker.DocumentEpoch()}
	select {
	case worker.requests <- query:
		return nil
	default:
		return ErrRequestQueueFull
	}
}

func (worker *Worker) readTable(ctx context.Context, request request) Result {
	focus, revision := worker.currentTableFocus()
	result := Result{Table: &TableResult{Move: request.table, Revision: revision}}
	if !focus.Valid() {
		result.Err = ErrNoCurrent
		return result
	}
	reader, ok := worker.nativeCapturerFor(focus).(tableReader)
	if !ok {
		result.Err = atspi.ErrNotInTable
		return result
	}
	deadline, cancel := context.WithTimeout(ctx, tableReadTimeout)
	defer cancel()
	result.Table.TableCell, result.Err = reader.ReadTable(deadline, focus, revision, request.table)
	return result
}
