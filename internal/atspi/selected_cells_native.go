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
	"slices"
)

// selectedSheetCells reads a small cell selection around the focused cell. The
// cell under the cursor alone does not count as a selection. Larger selections
// carry only their size, and no sheet is walked.
func (adapter *Adapter) selectedSheetCells(ctx context.Context, source *C.AtspiAccessible) *SelectedCellsError {
	if !IsLibreOfficeProcess(adapter.applicationProcess(source)) {
		return nil
	}
	grid := nativeTableGrid{}
	if nativeTableContainer(source) {
		grid.accessible = (*C.AtspiAccessible)(C.g_object_ref(C.gpointer(source)))
	} else if C.atspi_accessible_get_role(source, nil) == C.ATSPI_ROLE_TABLE_CELL {
		grid.accessible = C.atspi_accessible_get_parent(source, nil)
	}
	if grid.accessible == nil {
		return nil
	}
	defer grid.release()
	if !nativeSpreadsheetTable(grid.accessible) || grid.open() != nil {
		return nil
	}
	selection := captureLibreOfficeSelection(grid.accessible)
	if selection == nil || selection.Kind != "all" && selection.Count == 0 || selection.Kind == "cells" && selection.Count == 1 {
		return nil
	}
	result := &SelectedCellsError{Selection: *selection}
	if selection.Kind != "cells" || !selection.Complete {
		return result
	}
	cells := slices.Clone(selection.Cells)
	slices.SortFunc(cells, func(a, b LibreOfficeCell) int {
		if a.Row != b.Row {
			return a.Row - b.Row
		}
		return a.Column - b.Column
	})
	for _, cell := range cells {
		if ctx.Err() != nil {
			return nil
		}
		if text := libreOfficeHeaderText(grid.table, cell.Row, cell.Column); text != "" {
			result.Texts = append(result.Texts, text)
		}
	}
	return result
}
