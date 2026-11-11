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

package logging

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	duckTestLineInfo = `{"message":"starting Cthulhu","level":"INFO","source":"/srv/cthulhu/cmd/cthulhu/main.go:201","function":"main.run","pid":42,"time":"2026-11-04T03:58:47.316096257-05:00"}` + "\n"
	duckTestLineDup  = `{"message":"document navigation completed","level":"DEBUG","source":"/srv/cthulhu/internal/app/document_review.go:319","function":"example.present","level":3,"role":"heading","time":"2026-11-04T04:01:02.5-05:00"}` + "\n"
	duckTestLineErr  = `{"message":"speech delivery failed","level":"ERROR","source":"/srv/cthulhu/internal/app/speech.go:9","function":"example.deliver","error":"socket closed","time":"2026-11-04T04:02:03-05:00"}` + "\n"
)

func duckQuery(t *testing.T, path, query string) string {
	t.Helper()
	cli, err := exec.LookPath("duckdb")
	if err != nil {
		t.Skip("duckdb CLI not installed; cannot verify queryability")
	}
	output, err := exec.Command(cli, "-readonly", "-noheader", "-list", path, "-c", query).CombinedOutput()
	if err != nil {
		t.Fatalf("duckdb query %q: %v\n%s", query, err, output)
	}
	return strings.TrimSpace(string(output))
}

func TestDuckDBSinkStoresQueryableRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "debug.duckdb")
	writer, err := OpenDuckDB(path, false, 4242)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{duckTestLineInfo, duckTestLineDup, duckTestLineErr, "not a formatted record\n"} {
		if _, err := writer.Write([]byte(line)); err != nil {
			t.Fatalf("Write %q: %v", line, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(duckTestLineInfo)); !errors.Is(err, fs.ErrClosed) {
		t.Fatalf("write after close error = %v, want fs.ErrClosed", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("database permissions = %o, want 600", info.Mode().Perm())
	}

	if got := duckQuery(t, path, "SELECT count(*) FROM logs"); got != "4" {
		t.Fatalf("log rows = %s, want 4", got)
	}
	if got := duckQuery(t, path,
		"SELECT level FROM logs WHERE message = 'document navigation completed'"); got != "DEBUG" {
		t.Fatalf("typed level = %s, want DEBUG", got)
	}
	if got := duckQuery(t, path,
		"SELECT attrs->>'$.level' FROM logs WHERE message = 'document navigation completed'"); got != "3" {
		t.Fatalf("attrs level = %s, want 3", got)
	}
	if got := duckQuery(t, path,
		"SELECT attrs->>'$.error' FROM logs WHERE level = 'ERROR'"); got != "socket closed" {
		t.Fatalf("attrs error = %s", got)
	}
	// The unformatted line must be preserved, not dropped.
	if got := duckQuery(t, path, "SELECT message FROM logs WHERE level = 'UNKNOWN'"); got != "not a formatted record" {
		t.Fatalf("fallback message = %q", got)
	}
	if got := duckQuery(t, path,
		"SELECT count(DISTINCT session_id) || '|' || min(seq) || '|' || max(seq) FROM logs"); got != "1|1|4" {
		t.Fatalf("session/seq = %s, want 1|1|4", got)
	}
	if got := duckQuery(t, path, "SELECT pid FROM sessions"); got != "4242" {
		t.Fatalf("session pid = %s", got)
	}
	if got := duckQuery(t, path, "SELECT value FROM meta WHERE key = 'schema_version'"); got != duckDBSchemaVersion {
		t.Fatalf("schema_version = %s", got)
	}
	// Timestamps are real TIMESTAMPTZ values that support range filters.
	if got := duckQuery(t, path,
		"SELECT count(*) FROM logs WHERE level != 'UNKNOWN' AND ts >= TIMESTAMPTZ '2026-11-04 04:00:00-05:00'"); got != "2" {
		t.Fatalf("range-filtered rows = %s, want 2", got)
	}
}

func TestDuckDBSinkAppendsSessionsAndReplaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "debug.duckdb")
	write := func(appendExisting bool, line string) {
		t.Helper()
		writer, err := OpenDuckDB(path, appendExisting, 7)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
	}

	write(false, duckTestLineInfo)
	write(true, duckTestLineErr)
	if got := duckQuery(t, path, "SELECT count(*) || '|' || count(DISTINCT session_id) FROM logs"); got != "2|2" {
		t.Fatalf("after append rows|sessions = %s, want 2|2", got)
	}
	// Each session restarts its own sequence.
	if got := duckQuery(t, path, "SELECT count(*) FROM logs WHERE seq = 1"); got != "2" {
		t.Fatalf("seq=1 rows = %s, want 2", got)
	}

	write(false, duckTestLineDup)
	if got := duckQuery(t, path, "SELECT count(*) || '|' || count(DISTINCT session_id) FROM logs"); got != "1|1" {
		t.Fatalf("after replace rows|sessions = %s, want 1|1", got)
	}
}

func TestDuckDBSinkRejectsDirectoryAndForeignFile(t *testing.T) {
	if _, err := OpenDuckDB(t.TempDir(), false, 1); err == nil {
		t.Fatal("directory path accepted")
	}
	foreign := filepath.Join(t.TempDir(), "foreign.duckdb")
	if err := os.WriteFile(foreign, []byte("not a duckdb database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenDuckDB(foreign, true, 1); err == nil {
		t.Fatal("foreign file accepted in append mode")
	}
	// Replace mode discards the foreign file, mirroring OpenFile truncation.
	writer, err := OpenDuckDB(foreign, false, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

// At idle record rates the row-count threshold alone would leave the
// database empty for minutes; a record arriving after the flush interval
// must flush everything buffered so far.
func TestDuckDBSinkFlushesAfterInterval(t *testing.T) {
	path := filepath.Join(t.TempDir(), "debug.duckdb")
	sink, err := OpenDuckDB(path, false, 7)
	if err != nil {
		t.Fatal(err)
	}
	writer := sink.(*duckDBWriter)
	if wal, err := os.Stat(path + ".wal"); err == nil && wal.Mode().Perm() != 0o600 {
		t.Fatalf("wal permissions at open = %o, want 600", wal.Mode().Perm())
	}
	if _, err := writer.Write([]byte(duckTestLineInfo)); err != nil {
		t.Fatal(err)
	}
	if writer.pending != 1 {
		t.Fatalf("pending after one INFO record = %d, want 1 (buffered)", writer.pending)
	}
	writer.lastFlush = time.Now().Add(-2 * duckDBFlushInterval)
	if _, err := writer.Write([]byte(duckTestLineDup)); err != nil {
		t.Fatal(err)
	}
	if writer.pending != 0 {
		t.Fatalf("pending after interval record = %d, want 0 (flushed)", writer.pending)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if got := duckQuery(t, path, "SELECT count(*) FROM logs"); got != "2" {
		t.Fatalf("log rows = %s, want 2", got)
	}
}

func duckExecCLI(t *testing.T, path, statement string) {
	t.Helper()
	cli, err := exec.LookPath("duckdb")
	if err != nil {
		t.Skip("duckdb CLI not installed; cannot prepare fixture database")
	}
	if output, err := exec.Command(cli, path, "-c", statement).CombinedOutput(); err != nil {
		t.Fatalf("duckdb exec %q: %v\n%s", statement, err, output)
	}
}

// Promoted attributes must land in typed columns (queryable without JSON
// extraction or casts) while remaining in attrs.
func TestDuckDBSinkPromotedColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "debug.duckdb")
	writer, err := OpenDuckDB(path, false, 7)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{duckTestLineInfo, duckTestLineDup, duckTestLineErr} {
		if _, err := writer.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if got := duckQuery(t, path,
		"SELECT role FROM logs WHERE message = 'document navigation completed'"); got != "heading" {
		t.Fatalf("promoted role = %s, want heading", got)
	}
	if got := duckQuery(t, path,
		"SELECT error FROM logs WHERE level = 'ERROR'"); got != "socket closed" {
		t.Fatalf("promoted error = %s, want socket closed", got)
	}
	if got := duckQuery(t, path,
		"SELECT count(*) FROM logs WHERE role IS NULL"); got != "2" {
		t.Fatalf("null-role rows = %s, want 2", got)
	}
	// Column types are honest SQL types, not text.
	if got := duckQuery(t, path,
		"SELECT data_type FROM information_schema.columns WHERE table_name = 'logs' AND column_name = 'snapshot_duration'"); got != "BIGINT" {
		t.Fatalf("snapshot_duration type = %s, want BIGINT", got)
	}
	if got := duckQuery(t, path,
		"SELECT data_type FROM information_schema.columns WHERE table_name = 'logs' AND column_name = 'focused'"); got != "BOOLEAN" {
		t.Fatalf("focused type = %s, want BOOLEAN", got)
	}
}

// A v1 database (envelope columns and attrs only) must upgrade in place on
// append: existing rows keep their attrs and read NULL in the new columns.
func TestDuckDBSinkUpgradesV1Database(t *testing.T) {
	path := filepath.Join(t.TempDir(), "debug.duckdb")
	duckExecCLI(t, path, `
		CREATE TABLE meta (key VARCHAR PRIMARY KEY, value VARCHAR NOT NULL);
		INSERT INTO meta VALUES ('format', 'cthulhu-debug-log'), ('schema_version', '1');
		CREATE TABLE sessions (session_id VARCHAR PRIMARY KEY, started_at TIMESTAMPTZ NOT NULL, pid BIGINT NOT NULL);
		INSERT INTO sessions VALUES ('old-session', TIMESTAMPTZ '2026-11-04 03:58:47-05:00', 99);
		CREATE TABLE logs (seq BIGINT NOT NULL, session_id VARCHAR NOT NULL, ts TIMESTAMPTZ NOT NULL,
			level VARCHAR NOT NULL, message VARCHAR NOT NULL, source VARCHAR, function VARCHAR, attrs JSON NOT NULL);
		INSERT INTO logs VALUES (1, 'old-session', TIMESTAMPTZ '2026-11-04 03:58:47-05:00',
			'DEBUG', 'document navigation completed', NULL, NULL, '{"role":"heading"}');
	`)
	writer, err := OpenDuckDB(path, true, 7)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(duckTestLineDup)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if got := duckQuery(t, path, "SELECT value FROM meta WHERE key = 'schema_version'"); got != duckDBSchemaVersion {
		t.Fatalf("schema_version after upgrade = %s, want %s", got, duckDBSchemaVersion)
	}
	if got := duckQuery(t, path,
		"SELECT role || '|' || (attrs->>'$.role') FROM logs WHERE session_id != 'old-session'"); got != "heading|heading" {
		t.Fatalf("new row role column|attrs = %s", got)
	}
	if got := duckQuery(t, path,
		"SELECT (role IS NULL) || '|' || (attrs->>'$.role') FROM logs WHERE session_id = 'old-session'"); got != "true|heading" {
		t.Fatalf("old row role-null|attrs = %s, want true|heading", got)
	}
}

// Cancel is called synchronously by Diagnostics.Stop while it enforces its
// deadline, so it must only flag cancellation and return at once; records
// already appended are still flushed by the Close that follows.
func TestDuckDBSinkCancelIsNonBlocking(t *testing.T) {
	path := filepath.Join(t.TempDir(), "debug.duckdb")
	writer, err := OpenDuckDB(path, false, 7)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(duckTestLineInfo)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- writer.Cancel() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Cancel blocked")
	}
	if _, err := writer.Write([]byte(duckTestLineDup)); !errors.Is(err, fs.ErrClosed) {
		t.Fatalf("write after cancel error = %v, want fs.ErrClosed", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if got := duckQuery(t, path, "SELECT count(*) FROM logs"); got != "1" {
		t.Fatalf("log rows = %s, want 1 (pre-cancel record flushed by Close)", got)
	}
}
