// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package review

import (
	"context"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

type tableCall struct {
	focus    atspi.ObjectID
	revision uint64
	move     atspi.TableMove
}

type tableCapturer struct {
	fakeCapturer
	tableCalls []tableCall
}

func (capturer *tableCapturer) ReadTable(_ context.Context, focus atspi.ObjectID, revision uint64, move atspi.TableMove) (atspi.TableCell, error) {
	capturer.tableCalls = append(capturer.tableCalls, tableCall{focus, revision, move})
	cell := atspi.TableCell{Moved: !move.Reads()}
	cell.Cell.BusName, cell.Cell.Path = focus.BusName, "/cell"
	return cell, nil
}

func TestTableCommandsKeepOrderAndBecomeTheObjectOfInterest(t *testing.T) {
	capturer := &tableCapturer{}
	worker, cancel := startWorker(t, capturer, time.Second)
	defer cancel()
	defer worker.Stop(context.Background())
	worker.SyncFocus(objectID("/list"))
	worker.SetTableFocus(objectID("/row"))
	worker.SetTableFocus(objectID("/row"))
	moves := []atspi.TableMove{atspi.TableMoveRight, atspi.TableMoveDown, atspi.TableRow}
	for _, move := range moves {
		if err := worker.ReadTableFrom(CommandInput{}, move); err != nil {
			t.Fatal(err)
		}
	}
	var last Result
	for index, move := range moves {
		last = <-worker.Results()
		if last.Err != nil || last.Table == nil || last.Table.Move != move {
			t.Fatalf("result %d: %+v", index, last)
		}
	}
	// The last result is in, so the worker is done with the list of calls.
	for index, call := range capturer.tableCalls {
		if call.focus != objectID("/row") || call.move != moves[index] {
			t.Fatalf("call %d: %+v", index, call)
		}
	}
	if capturer.tableCalls[0].revision != capturer.tableCalls[2].revision || !worker.CurrentTableResult(*last.Table) {
		t.Error("an unchanged focus started again from its own cell")
	}
	interest, err := worker.ObjectOfInterest(t.Context())
	if err != nil || interest.Object != objectID("/cell") || interest.Offset != -1 {
		t.Errorf("object of interest: %+v %v", interest, err)
	}
	worker.SetTableFocus(objectID("/other"))
	if worker.CurrentTableResult(*last.Table) {
		t.Error("a result for the previous focus is still current")
	}
	worker.SyncFocus(objectID("/other"))
	if interest, err = worker.ObjectOfInterest(t.Context()); err != nil || interest.Object != objectID("/other") {
		t.Errorf("object of interest after focus moved: %+v %v", interest, err)
	}
	if worker.ReadTableFrom(CommandInput{}, 0) == nil {
		t.Error("an invalid command was accepted")
	}
}
