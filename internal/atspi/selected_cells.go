// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

// SelectedCellsError means the selection is spreadsheet cells, not text.
type SelectedCellsError struct {
	Selection LibreOfficeSelection
	// Texts holds the filled cells of a selection small enough to read, in
	// reading order. It is empty when every cell is blank.
	Texts []string
}

func (*SelectedCellsError) Error() string { return "spreadsheet cells are selected" }
