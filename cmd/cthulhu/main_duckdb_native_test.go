//go:build duckdb && cgo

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
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// --debug-db and --debug-file together must both receive the session: the
// NDJSON file stays available for existing tooling while the database gets
// the same records in queryable form.
func TestDebugDBAndFileBothReceiveRecords(t *testing.T) {
	directory := t.TempDir()
	databasePath := filepath.Join(directory, "debug.duckdb")
	logPath := filepath.Join(directory, "debug.log")
	configPath := filepath.Join(directory, "absent.toml")
	var stdout, stderr bytes.Buffer
	if err := run(context.Background(), []string{
		"--check-config", "--config", configPath,
		"--debug-file", logPath, "--debug-db", databasePath,
	}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if stderr.Len() != 0 {
		t.Fatalf("debug sinks wrote to terminal: %q", stderr.String())
	}
	logData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logData), `"starting Cthulhu"`) {
		t.Fatalf("debug file missing startup record: %s", logData)
	}

	cli, err := exec.LookPath("duckdb")
	if err != nil {
		t.Skip("duckdb CLI not installed; cannot verify database contents")
	}
	output, err := exec.Command(cli, "-readonly", "-noheader", "-list", databasePath,
		"-c", "SELECT message || '|' || (attrs->>'$.pid' IS NOT NULL) FROM logs WHERE seq = 1").CombinedOutput()
	if err != nil {
		t.Fatalf("duckdb query: %v\n%s", err, output)
	}
	if got := strings.TrimSpace(string(output)); got != "starting Cthulhu|true" {
		t.Fatalf("first database record = %q", got)
	}
}

func TestDebugDBOpenFailure(t *testing.T) {
	var output bytes.Buffer
	err := run(context.Background(), []string{"--debug-db", t.TempDir()}, &output, &output)
	if err == nil || !strings.Contains(err.Error(), "open debug database") {
		t.Fatalf("error = %v", err)
	}
}
