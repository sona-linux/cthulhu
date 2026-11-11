//go:build !duckdb || !cgo

// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version.
//
// This program is distributed in the hope that it will be useful, but WITHOUT
// ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for
// more details.
//
// You should have received a copy of the GNU General Public License along with
// this program. If not, see <https://www.gnu.org/licenses/gpl-3.0.html>.

package logging

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestOpenDuckDBUnavailableWithoutBuildTag(t *testing.T) {
	writer, err := OpenDuckDB(filepath.Join(t.TempDir(), "debug.duckdb"), false, 1)
	if writer != nil {
		t.Fatalf("writer = %v, want nil", writer)
	}
	if !errors.Is(err, ErrDuckDBUnavailable) {
		t.Fatalf("error = %v, want ErrDuckDBUnavailable", err)
	}
}
