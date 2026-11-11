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

package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/logging"
)

func TestDebugDBUnavailableWithoutBuildTag(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "debug.duckdb")
	var output bytes.Buffer
	err := run(context.Background(), []string{"--debug-db", databasePath}, &output, &output)
	if !errors.Is(err, logging.ErrDuckDBUnavailable) {
		t.Fatalf("error = %v, want ErrDuckDBUnavailable", err)
	}
	if !strings.Contains(err.Error(), "open debug database") {
		t.Fatalf("error = %v, want open context", err)
	}
}

func TestAppendAcceptsDebugDBAsSink(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "debug.duckdb")
	var output bytes.Buffer
	err := run(context.Background(), []string{"--append", "--debug-db", databasePath}, &output, &output)
	if err != nil && strings.Contains(err.Error(), "--append requires") {
		t.Fatalf("--append rejected --debug-db as its sink: %v", err)
	}
	// In this build the run then fails opening the database instead.
	if !errors.Is(err, logging.ErrDuckDBUnavailable) {
		t.Fatalf("error = %v, want ErrDuckDBUnavailable", err)
	}
}
