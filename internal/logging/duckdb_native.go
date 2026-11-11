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

/*
#cgo LDFLAGS: -ldl
#include <duckdb.h>
#include <dlfcn.h>
#include <stdint.h>
#include <stdlib.h>

// libduckdb is an optional runtime dependency (an Arch optdepend): the
// reader must start and run on systems without it, so the library is
// dlopen'ed only when --debug-db is actually used instead of being linked.
// The header is still needed at build time; the pointers below take their
// types from it, so calls through them are checked against the installed
// header exactly like direct calls would be.

#define CTH_DUCK_PTR(name) static __typeof__(&name) cth_p_##name
CTH_DUCK_PTR(duckdb_create_config);
CTH_DUCK_PTR(duckdb_set_config);
CTH_DUCK_PTR(duckdb_destroy_config);
CTH_DUCK_PTR(duckdb_open_ext);
CTH_DUCK_PTR(duckdb_free);
CTH_DUCK_PTR(duckdb_connect);
CTH_DUCK_PTR(duckdb_query);
CTH_DUCK_PTR(duckdb_result_error);
CTH_DUCK_PTR(duckdb_destroy_result);
CTH_DUCK_PTR(duckdb_row_count);
CTH_DUCK_PTR(duckdb_value_varchar);
CTH_DUCK_PTR(duckdb_appender_create);
CTH_DUCK_PTR(duckdb_appender_error);
CTH_DUCK_PTR(duckdb_appender_begin_row);
CTH_DUCK_PTR(duckdb_append_int64);
CTH_DUCK_PTR(duckdb_append_varchar_length);
CTH_DUCK_PTR(duckdb_create_timestamp_tz);
CTH_DUCK_PTR(duckdb_append_value);
CTH_DUCK_PTR(duckdb_destroy_value);
CTH_DUCK_PTR(duckdb_append_null);
CTH_DUCK_PTR(duckdb_append_bool);
CTH_DUCK_PTR(duckdb_appender_end_row);
CTH_DUCK_PTR(duckdb_appender_flush);
CTH_DUCK_PTR(duckdb_appender_close);
CTH_DUCK_PTR(duckdb_appender_destroy);
CTH_DUCK_PTR(duckdb_disconnect);
CTH_DUCK_PTR(duckdb_close);

// cth_duckdb_load resolves every symbol the sink uses from the library at
// path. It returns NULL on success or a diagnostic string (dlerror output or
// a string literal; neither must be freed) on failure.
static const char *cth_duckdb_load(const char *path) {
	void *handle = dlopen(path, RTLD_NOW | RTLD_LOCAL);
	if (!handle) return dlerror();
#define CTH_DUCK_SYM(name) do { \
		*(void **)(&cth_p_##name) = dlsym(handle, #name); \
		if (!cth_p_##name) return "missing symbol " #name; \
	} while (0)
	CTH_DUCK_SYM(duckdb_create_config);
	CTH_DUCK_SYM(duckdb_set_config);
	CTH_DUCK_SYM(duckdb_destroy_config);
	CTH_DUCK_SYM(duckdb_open_ext);
	CTH_DUCK_SYM(duckdb_free);
	CTH_DUCK_SYM(duckdb_connect);
	CTH_DUCK_SYM(duckdb_query);
	CTH_DUCK_SYM(duckdb_result_error);
	CTH_DUCK_SYM(duckdb_destroy_result);
	CTH_DUCK_SYM(duckdb_row_count);
	CTH_DUCK_SYM(duckdb_value_varchar);
	CTH_DUCK_SYM(duckdb_appender_create);
	CTH_DUCK_SYM(duckdb_appender_error);
	CTH_DUCK_SYM(duckdb_appender_begin_row);
	CTH_DUCK_SYM(duckdb_append_int64);
	CTH_DUCK_SYM(duckdb_append_varchar_length);
	CTH_DUCK_SYM(duckdb_create_timestamp_tz);
	CTH_DUCK_SYM(duckdb_append_value);
	CTH_DUCK_SYM(duckdb_destroy_value);
	CTH_DUCK_SYM(duckdb_append_null);
	CTH_DUCK_SYM(duckdb_append_bool);
	CTH_DUCK_SYM(duckdb_appender_end_row);
	CTH_DUCK_SYM(duckdb_appender_flush);
	CTH_DUCK_SYM(duckdb_appender_close);
	CTH_DUCK_SYM(duckdb_appender_destroy);
	CTH_DUCK_SYM(duckdb_disconnect);
	CTH_DUCK_SYM(duckdb_close);
#undef CTH_DUCK_SYM
	return NULL;
}

static duckdb_state cth_duckdb_create_config(duckdb_config *out) {
	return cth_p_duckdb_create_config(out);
}
static duckdb_state cth_duckdb_set_config(duckdb_config config, const char *name, const char *option) {
	return cth_p_duckdb_set_config(config, name, option);
}
static void cth_duckdb_destroy_config(duckdb_config *config) {
	cth_p_duckdb_destroy_config(config);
}
static duckdb_state cth_duckdb_open_ext(const char *path, duckdb_database *out, duckdb_config config, char **err) {
	return cth_p_duckdb_open_ext(path, out, config, err);
}
static void cth_duckdb_free(void *pointer) {
	cth_p_duckdb_free(pointer);
}
static duckdb_state cth_duckdb_connect(duckdb_database database, duckdb_connection *out) {
	return cth_p_duckdb_connect(database, out);
}
static duckdb_state cth_duckdb_query(duckdb_connection connection, const char *query, duckdb_result *out) {
	return cth_p_duckdb_query(connection, query, out);
}
static const char *cth_duckdb_result_error(duckdb_result *result) {
	return cth_p_duckdb_result_error(result);
}
static void cth_duckdb_destroy_result(duckdb_result *result) {
	cth_p_duckdb_destroy_result(result);
}
static idx_t cth_duckdb_row_count(duckdb_result *result) {
	return cth_p_duckdb_row_count(result);
}
static char *cth_duckdb_value_varchar(duckdb_result *result, idx_t column, idx_t row) {
	return cth_p_duckdb_value_varchar(result, column, row);
}
static duckdb_state cth_duckdb_appender_create(duckdb_connection connection, const char *schema, const char *table, duckdb_appender *out) {
	return cth_p_duckdb_appender_create(connection, schema, table, out);
}
static const char *cth_duckdb_appender_error(duckdb_appender appender) {
	return cth_p_duckdb_appender_error(appender);
}
static duckdb_state cth_duckdb_appender_begin_row(duckdb_appender appender) {
	return cth_p_duckdb_appender_begin_row(appender);
}
static duckdb_state cth_duckdb_append_int64(duckdb_appender appender, int64_t value) {
	return cth_p_duckdb_append_int64(appender, value);
}
static duckdb_state cth_duckdb_append_varchar_length(duckdb_appender appender, const char *text, idx_t length) {
	return cth_p_duckdb_append_varchar_length(appender, text, length);
}
static duckdb_value cth_duckdb_create_timestamp_tz(duckdb_timestamp input) {
	return cth_p_duckdb_create_timestamp_tz(input);
}
static duckdb_state cth_duckdb_append_value(duckdb_appender appender, duckdb_value value) {
	return cth_p_duckdb_append_value(appender, value);
}
static void cth_duckdb_destroy_value(duckdb_value *value) {
	cth_p_duckdb_destroy_value(value);
}
static duckdb_state cth_duckdb_append_null(duckdb_appender appender) {
	return cth_p_duckdb_append_null(appender);
}
static duckdb_state cth_duckdb_append_bool(duckdb_appender appender, bool value) {
	return cth_p_duckdb_append_bool(appender, value);
}
static duckdb_state cth_duckdb_appender_end_row(duckdb_appender appender) {
	return cth_p_duckdb_appender_end_row(appender);
}
static duckdb_state cth_duckdb_appender_flush(duckdb_appender appender) {
	return cth_p_duckdb_appender_flush(appender);
}
static duckdb_state cth_duckdb_appender_close(duckdb_appender appender) {
	return cth_p_duckdb_appender_close(appender);
}
static void cth_duckdb_appender_destroy(duckdb_appender *appender) {
	cth_p_duckdb_appender_destroy(appender);
}
static void cth_duckdb_disconnect(duckdb_connection *connection) {
	cth_p_duckdb_disconnect(connection);
}
static void cth_duckdb_close(duckdb_database *database) {
	cth_p_duckdb_close(database);
}
*/
import "C"

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

// This sink uses the system libduckdb C API directly instead of the duckdb-go
// driver: duckdb-go bundles its own engine build, which can write a storage
// format the system duckdb CLI (the tool agents query logs with) cannot
// read, and it inflates the binary by tens of megabytes plus dozens of
// module dependencies for a debug-only sink. The system library always
// matches the same system's CLI, and loading it with dlopen keeps it an
// optional runtime dependency: builds need the duckdb headers (hence the
// duckdb build tag, mirroring brlapi), but the resulting reader starts and
// runs normally on systems without libduckdb, and only --debug-db fails.

// Rows are buffered in the appender only briefly: a flush happens at
// duckDBFlushRows, on the first record at least duckDBFlushInterval after
// the previous flush, and immediately for WARN and ERROR records so crash
// diagnostics reach the database. A hard crash can still lose the rows
// buffered since the last flush, unlike the file sink, which writes every
// record straight away; the database otherwise trails live activity by
// about a second, so it can be inspected (from a file copy, while the
// reader holds the write lock) during a session.
const (
	duckDBFlushRows     = 512
	duckDBFlushInterval = time.Second
)

var emptyDuckText = C.CString("")

// Runtime packages install a versioned soname; the unversioned name is the
// development symlink (present in Arch's duckdb package, absent from some
// other distributions' runtime packages).
var duckLibraryCandidates = []string{"libduckdb.so.1", "libduckdb.so"}

var (
	duckLoadOnce sync.Once
	duckLoadErr  error
)

func loadDuckDBLibrary() error {
	duckLoadOnce.Do(func() {
		var failures []string
		for _, candidate := range duckLibraryCandidates {
			cname := C.CString(candidate)
			message := C.cth_duckdb_load(cname)
			C.free(unsafe.Pointer(cname))
			if message == nil {
				return
			}
			failures = append(failures, candidate+": "+C.GoString(message))
		}
		duckLoadErr = fmt.Errorf(
			"%w: cannot load libduckdb (%s); install the duckdb package to use --debug-db",
			ErrDuckDBUnavailable, strings.Join(failures, "; "))
	})
	return duckLoadErr
}

type duckDBWriter struct {
	path      string
	database  C.duckdb_database
	conn      C.duckdb_connection
	appender  C.duckdb_appender
	sessionID string
	seq       int64
	pending   int
	lastFlush time.Time

	mutex     sync.Mutex
	closeOnce sync.Once
	closed    bool
	writeErr  error
	closeErr  error
	cancelled atomic.Bool
}

// OpenDuckDB opens a DuckDB database at path as a diagnostics sink. Without
// appendExisting, any existing database at path is replaced, mirroring
// OpenFile. With it, existing sessions are kept and this run is recorded as
// a new session row. The sink receives the same redacted NDJSON records as
// the file sink, so redaction in Handler.format protects both.
func OpenDuckDB(path string, appendExisting bool, pid int) (DiagnosticsWriter, error) {
	if path == "" || path == "." || path == ".." {
		return nil, errors.New("invalid diagnostics database path")
	}
	// Load before touching the filesystem: without the library we must not
	// delete an existing database we then cannot replace.
	if err := loadDuckDBLibrary(); err != nil {
		return nil, err
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return nil, fmt.Errorf("diagnostics database path is a directory: %s", path)
	}
	if !appendExisting {
		for _, target := range []string{path, path + ".wal"} {
			if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("replace diagnostics database: %w", err)
			}
		}
	}

	sessionID, err := newSessionID()
	if err != nil {
		return nil, err
	}
	writer := &duckDBWriter{path: path, sessionID: sessionID}
	if err := writer.open(pid); err != nil {
		return nil, err
	}
	return writer, nil
}

func (writer *duckDBWriter) open(pid int) (err error) {
	// Every failure past a successful open must release the handles already
	// acquired and leave the writer in the closed state.
	defer func() {
		if err != nil {
			writer.closed = true
			writer.teardown()
		}
	}()

	var config C.duckdb_config
	if C.cth_duckdb_create_config(&config) == C.DuckDBError {
		return errors.New("create duckdb config")
	}
	threads := C.CString("threads")
	one := C.CString("1")
	setState := C.cth_duckdb_set_config(config, threads, one)
	C.free(unsafe.Pointer(threads))
	C.free(unsafe.Pointer(one))
	if setState == C.DuckDBError {
		C.cth_duckdb_destroy_config(&config)
		return errors.New("configure duckdb threads")
	}

	cpath := C.CString(writer.path)
	var openErr *C.char
	state := C.cth_duckdb_open_ext(cpath, &writer.database, config, &openErr)
	C.free(unsafe.Pointer(cpath))
	C.cth_duckdb_destroy_config(&config)
	if state == C.DuckDBError {
		message := C.GoString(openErr)
		C.cth_duckdb_free(unsafe.Pointer(openErr))
		return fmt.Errorf("open diagnostics database: %s", message)
	}

	// DuckDB creates the file with process umask permissions and rejects a
	// pre-created empty file, so restrict it immediately: debug records can
	// contain spoken text and the file sink creates its log at 0600.
	if chmodErr := os.Chmod(writer.path, 0o600); chmodErr != nil {
		return fmt.Errorf("restrict diagnostics database permissions: %w", chmodErr)
	}

	if C.cth_duckdb_connect(writer.database, &writer.conn) == C.DuckDBError {
		return errors.New("connect diagnostics database")
	}
	for _, statement := range []string{duckDBCreateMeta, duckDBCreateSessions, duckDBCreateLogs} {
		if execErr := duckExec(writer.conn, statement); execErr != nil {
			return execErr
		}
	}
	version, found, queryErr := duckQueryVarchar(writer.conn,
		"SELECT value FROM meta WHERE key = 'schema_version'")
	if queryErr != nil {
		return queryErr
	}
	if found && version == duckDBSchemaVersionV1 {
		// v1 stored every attribute in attrs only. Append the promoted
		// columns (existing rows read NULL there; nothing is lost because
		// attrs is complete) and restamp the version.
		for _, attr := range promotedAttrs {
			statement := fmt.Sprintf("ALTER TABLE logs ADD COLUMN IF NOT EXISTS \"%s\" %s", attr.key, attr.sqlType())
			if execErr := duckExec(writer.conn, statement); execErr != nil {
				return execErr
			}
		}
		if execErr := duckExec(writer.conn,
			"UPDATE meta SET value = '"+duckDBSchemaVersion+"' WHERE key = 'schema_version'"); execErr != nil {
			return execErr
		}
	} else if found && version != duckDBSchemaVersion {
		return fmt.Errorf("unsupported diagnostics database schema version %q (want %q); use a new file or omit --append",
			version, duckDBSchemaVersion)
	}
	if !found {
		for _, statement := range []string{
			"INSERT INTO meta VALUES ('format', 'cthulhu-debug-log') ON CONFLICT DO NOTHING",
			"INSERT INTO meta VALUES ('schema_version', '" + duckDBSchemaVersion + "') ON CONFLICT DO NOTHING",
		} {
			if execErr := duckExec(writer.conn, statement); execErr != nil {
				return execErr
			}
		}
	}
	// sessionID is generated by newSessionID from random bytes (hex and
	// dashes only) and the timestamp is RFC3339, so both are safe SQL
	// literal content.
	insertSession := fmt.Sprintf(
		"INSERT INTO sessions VALUES ('%s', TIMESTAMPTZ '%s', %d)",
		writer.sessionID, time.Now().UTC().Format(time.RFC3339Nano), pid)
	if execErr := duckExec(writer.conn, insertSession); execErr != nil {
		return execErr
	}

	table := C.CString("logs")
	state = C.cth_duckdb_appender_create(writer.conn, nil, table, &writer.appender)
	C.free(unsafe.Pointer(table))
	if state == C.DuckDBError {
		return fmt.Errorf("create diagnostics appender: %s", duckAppenderError(writer.appender))
	}
	writer.lastFlush = time.Now()
	// Schema and session setup already wrote through the WAL; restrict it
	// now rather than waiting for the first flush.
	_ = os.Chmod(writer.path+".wal", 0o600)
	return nil
}

func (writer *duckDBWriter) Write(data []byte) (int, error) {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	if writer.closed || writer.cancelled.Load() {
		return 0, fmt.Errorf("write diagnostics database: %w", fs.ErrClosed)
	}
	if writer.writeErr != nil {
		return 0, writer.writeErr
	}
	record, ok := parseLogRecord(data)
	if !ok {
		// The formatter is the only producer, so this should not happen;
		// keep the raw record rather than silently dropping it.
		record = parsedRecord{
			timestamp: time.Now(),
			level:     "UNKNOWN",
			message:   strings.TrimRight(string(data), "\n"),
			attrs:     "{}",
		}
	}
	if err := writer.appendRecord(record); err != nil {
		writer.writeErr = err
		return 0, err
	}
	writer.pending++
	if writer.pending >= duckDBFlushRows || record.level == "WARN" || record.level == "ERROR" ||
		time.Since(writer.lastFlush) >= duckDBFlushInterval {
		if err := writer.flushLocked(); err != nil {
			writer.writeErr = err
			return 0, err
		}
	}
	return len(data), nil
}

// appendRecord appends one row in logs table column order.
func (writer *duckDBWriter) appendRecord(record parsedRecord) error {
	writer.seq++
	app := writer.appender
	if C.cth_duckdb_appender_begin_row(app) == C.DuckDBError {
		return writer.appendError("begin row")
	}
	if C.cth_duckdb_append_int64(app, C.int64_t(writer.seq)) == C.DuckDBError {
		return writer.appendError("append seq")
	}
	if duckAppendText(app, writer.sessionID) == C.DuckDBError {
		return writer.appendError("append session_id")
	}
	timestamp := C.duckdb_timestamp{micros: C.int64_t(record.timestamp.UnixMicro())}
	value := C.cth_duckdb_create_timestamp_tz(timestamp)
	state := C.cth_duckdb_append_value(app, value)
	C.cth_duckdb_destroy_value(&value)
	if state == C.DuckDBError {
		return writer.appendError("append ts")
	}
	for _, field := range []struct {
		name string
		text string
	}{
		{"level", record.level},
		{"message", record.message},
	} {
		if duckAppendText(app, field.text) == C.DuckDBError {
			return writer.appendError("append " + field.name)
		}
	}
	for _, field := range []struct {
		name string
		text string
	}{
		{"source", record.source},
		{"function", record.function},
	} {
		if field.text == "" {
			if C.cth_duckdb_append_null(app) == C.DuckDBError {
				return writer.appendError("append " + field.name)
			}
			continue
		}
		if duckAppendText(app, field.text) == C.DuckDBError {
			return writer.appendError("append " + field.name)
		}
	}
	if duckAppendText(app, record.attrs) == C.DuckDBError {
		return writer.appendError("append attrs")
	}
	for i, attr := range promotedAttrs {
		var value promotedValue
		if i < len(record.promoted) {
			value = record.promoted[i]
		}
		if !value.valid {
			if C.cth_duckdb_append_null(app) == C.DuckDBError {
				return writer.appendError("append " + attr.key)
			}
			continue
		}
		var state C.duckdb_state
		switch attr.kind {
		case promotedText:
			state = duckAppendText(app, value.text)
		case promotedInt:
			state = C.cth_duckdb_append_int64(app, C.int64_t(value.integer))
		case promotedBool:
			state = C.cth_duckdb_append_bool(app, C.bool(value.boolean))
		}
		if state == C.DuckDBError {
			return writer.appendError("append " + attr.key)
		}
	}
	if C.cth_duckdb_appender_end_row(app) == C.DuckDBError {
		return writer.appendError("end row")
	}
	return nil
}

func (writer *duckDBWriter) appendError(step string) error {
	return fmt.Errorf("write diagnostics database (%s): %s", step, duckAppenderError(writer.appender))
}

func (writer *duckDBWriter) flushLocked() error {
	if C.cth_duckdb_appender_flush(writer.appender) == C.DuckDBError {
		return fmt.Errorf("flush diagnostics database: %s", duckAppenderError(writer.appender))
	}
	writer.pending = 0
	writer.lastFlush = time.Now()
	// The write-ahead log holds recent records until checkpoint; restrict it
	// too whenever it exists. Best effort: DuckDB may not have created it.
	_ = os.Chmod(writer.path+".wal", 0o600)
	return nil
}

// Cancel flags the sink cancelled and returns immediately. Diagnostics.Stop
// calls Cancel synchronously while enforcing its deadline, so it must never
// wait for an in-flight appender call or run the closing flush/checkpoint;
// that teardown belongs to Close, which the diagnostics writer goroutine
// calls after its queue drains. This mirrors fileWriter, whose Cancel is a
// bare file close that never waits for an in-flight Write.
func (writer *duckDBWriter) Cancel() error {
	writer.cancelled.Store(true)
	return nil
}

func (writer *duckDBWriter) Close() error {
	writer.closeOnce.Do(func() {
		writer.mutex.Lock()
		defer writer.mutex.Unlock()
		writer.closed = true
		if writer.appender != nil && C.cth_duckdb_appender_close(writer.appender) == C.DuckDBError {
			writer.closeErr = fmt.Errorf("close diagnostics appender: %s",
				duckAppenderError(writer.appender))
		}
		writer.teardown()
	})
	return writer.closeErr
}

// teardown releases any handles still held, in reverse acquisition order.
// Callers outside open must hold the mutex.
func (writer *duckDBWriter) teardown() {
	if writer.appender != nil {
		C.cth_duckdb_appender_destroy(&writer.appender)
	}
	if writer.conn != nil {
		C.cth_duckdb_disconnect(&writer.conn)
	}
	if writer.database != nil {
		C.cth_duckdb_close(&writer.database)
	}
}

func duckExec(conn C.duckdb_connection, sql string) error {
	csql := C.CString(sql)
	defer C.free(unsafe.Pointer(csql))
	var result C.duckdb_result
	if C.cth_duckdb_query(conn, csql, &result) == C.DuckDBError {
		message := C.GoString(C.cth_duckdb_result_error(&result))
		C.cth_duckdb_destroy_result(&result)
		return fmt.Errorf("diagnostics database statement: %s", message)
	}
	C.cth_duckdb_destroy_result(&result)
	return nil
}

func duckQueryVarchar(conn C.duckdb_connection, sql string) (string, bool, error) {
	csql := C.CString(sql)
	defer C.free(unsafe.Pointer(csql))
	var result C.duckdb_result
	if C.cth_duckdb_query(conn, csql, &result) == C.DuckDBError {
		message := C.GoString(C.cth_duckdb_result_error(&result))
		C.cth_duckdb_destroy_result(&result)
		return "", false, fmt.Errorf("diagnostics database query: %s", message)
	}
	defer C.cth_duckdb_destroy_result(&result)
	if C.cth_duckdb_row_count(&result) == 0 {
		return "", false, nil
	}
	text := C.cth_duckdb_value_varchar(&result, 0, 0)
	value := C.GoString(text)
	C.cth_duckdb_free(unsafe.Pointer(text))
	return value, true, nil
}

func duckAppendText(app C.duckdb_appender, text string) C.duckdb_state {
	if len(text) == 0 {
		return C.cth_duckdb_append_varchar_length(app, emptyDuckText, 0)
	}
	// The length variant preserves embedded NUL bytes that JSON decoding can
	// legitimately produce ("\u0000"); the NUL-terminated variant truncates.
	state := C.cth_duckdb_append_varchar_length(
		app, (*C.char)(unsafe.Pointer(unsafe.StringData(text))), C.idx_t(len(text)))
	// StringData must stay live across the call above.
	_ = text
	return state
}

func duckAppenderError(app C.duckdb_appender) string {
	if app == nil {
		return "unknown error"
	}
	return C.GoString(C.cth_duckdb_appender_error(app))
}

func newSessionID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate diagnostics session id: %w", err)
	}
	raw[6] = raw[6]&0x0f | 0x40
	raw[8] = raw[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]), nil
}
