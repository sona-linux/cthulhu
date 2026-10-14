// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package presentation

import (
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
)

func TestLibreOfficeCellValueCoordinatesAndDisplayedText(t *testing.T) {
	for _, value := range []string{"42", "", "é  猫"} {
		snapshot := atspi.Snapshot{Role: "table cell", Name: "B3", Text: value, ApplicationProcess: "soffice.bin",
			LibreOffice: &atspi.LibreOfficeContext{InSpreadsheet: true, Cell: true, CellText: value, Coordinates: "B3"}}
		want := value + ", B3"
		if value == "" {
			want = "blank, B3"
		}
		if got := FocusText(snapshot); got != want {
			t.Fatalf("cell %q = %q, want %q", value, got, want)
		}
		reading := config.DefaultSettings().Reading
		reading.OnlySpeakDisplayedText = true
		options := DefaultOptions()
		options.Reading = &reading
		if got := FocusTextWithOptions(snapshot, options); got != value {
			t.Fatalf("displayed cell %q = %q", value, got)
		}
		if snapshot.Name != "B3" || snapshot.Text != value {
			t.Fatal("presentation mutated native semantics")
		}
	}
}

func TestLibreOfficePresentationRequiresVerifiedCellContext(t *testing.T) {
	for _, process := range []string{"", "chromium", "steamwebhelper"} {
		snapshot := atspi.Snapshot{Role: "table cell", Name: "B3", Text: "42", ApplicationProcess: process,
			LibreOffice: &atspi.LibreOfficeContext{InSpreadsheet: true, Cell: true, CellText: "wrong", Coordinates: "wrong"}}
		if got := FocusText(snapshot); got != "B3, 42" {
			t.Fatalf("other process %q got LibreOffice policy: %q", process, got)
		}
	}
}
