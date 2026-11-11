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
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// ErrDuckDBUnavailable reports that DuckDB debug logging cannot be used in
// this build or on this system: either the build was compiled without
// -tags duckdb, or libduckdb could not be loaded at runtime.
var ErrDuckDBUnavailable = errors.New("duckdb debug logging unavailable (requires a -tags duckdb build and an installed libduckdb)")

// Debug database schema. The fields Handler.format emits for every record
// become typed columns, and so do the record attributes listed in
// promotedAttrs: keys that real logs show are frequent, scalar, and
// type-stable, which makes them honest filter and aggregate dimensions for
// SQL (real types, column statistics, no JSON extraction). Everything else
// is preserved verbatim in the attrs JSON column, promoted keys included,
// because the full key set is open-ended (over 100 keys, nested objects
// and arrays, occasional type changes), so one column per key is not
// viable. Promoted columns follow attrs so a v1 database upgrades in
// place by appending them.
const (
	duckDBSchemaVersion   = "2"
	duckDBSchemaVersionV1 = "1"

	duckDBCreateMeta = `CREATE TABLE IF NOT EXISTS meta (
		key VARCHAR PRIMARY KEY,
		value VARCHAR NOT NULL
	)`
	duckDBCreateSessions = `CREATE TABLE IF NOT EXISTS sessions (
		session_id VARCHAR PRIMARY KEY,
		started_at TIMESTAMPTZ NOT NULL,
		pid BIGINT NOT NULL
	)`
)

// Column order here is the appender order in duckdb_native.go.
var duckDBCreateLogs = buildLogsDDL()

func buildLogsDDL() string {
	var ddl strings.Builder
	ddl.WriteString(`CREATE TABLE IF NOT EXISTS logs (
		seq BIGINT NOT NULL,
		session_id VARCHAR NOT NULL,
		ts TIMESTAMPTZ NOT NULL,
		level VARCHAR NOT NULL,
		message VARCHAR NOT NULL,
		source VARCHAR,
		function VARCHAR,
		attrs JSON NOT NULL`)
	for _, attr := range promotedAttrs {
		fmt.Fprintf(&ddl, ",\n\t\t\"%s\" %s", attr.key, attr.sqlType())
	}
	ddl.WriteString("\n\t)")
	return ddl.String()
}

type promotedKind int

const (
	promotedText promotedKind = iota
	promotedInt
	promotedBool
)

type promotedAttr struct {
	key  string
	kind promotedKind
}

func (attr promotedAttr) sqlType() string {
	switch attr.kind {
	case promotedInt:
		return "BIGINT"
	case promotedBool:
		return "BOOLEAN"
	default:
		return "VARCHAR"
	}
}

// promotedAttrs was derived by profiling real debug sessions: every key
// here is scalar and single-typed (null aside) at meaningful frequency, or
// carries errors. Free-text payloads (utterance, speech_text) stay in
// attrs only; they are content, not dimensions.
var promotedAttrs = []promotedAttr{
	{key: "role", kind: promotedText},
	{key: "type", kind: promotedText},
	{key: "bus", kind: promotedText},
	{key: "source_path", kind: promotedText},
	{key: "application", kind: promotedText},
	{key: "window_path", kind: promotedText},
	{key: "native_type", kind: promotedText},
	{key: "origin_path", kind: promotedText},
	{key: "window_bus", kind: promotedText},
	{key: "focus_outside_document", kind: promotedText},
	{key: "radio_group_name", kind: promotedText},
	{key: "editable_root", kind: promotedText},
	{key: "read_only_combo", kind: promotedText},
	{key: "key", kind: promotedText},
	{key: "cause", kind: promotedText},
	{key: "reason", kind: promotedText},
	{key: "command", kind: promotedText},
	{key: "object_path", kind: promotedText},
	{key: "capture_reason", kind: promotedText},
	{key: "error", kind: promotedText},
	{key: "component", kind: promotedText},
	{key: "service", kind: promotedText},

	{key: "window_recovered", kind: promotedBool},
	{key: "focused", kind: promotedBool},
	{key: "browser_tab", kind: promotedBool},
	{key: "selected", kind: promotedBool},
	{key: "checked", kind: promotedBool},
	{key: "prompt_message_present", kind: promotedBool},
	{key: "editable", kind: promotedBool},
	{key: "autocomplete", kind: promotedBool},
	{key: "autocomplete_popup", kind: promotedBool},
	{key: "native_caret_known", kind: promotedBool},
	{key: "input_repeat", kind: promotedBool},
	{key: "append", kind: promotedBool},
	{key: "interrupt_previous", kind: promotedBool},
	{key: "character", kind: promotedBool},
	{key: "custom_echo", kind: promotedBool},
	{key: "moved", kind: promotedBool},
	{key: "has_offset", kind: promotedBool},

	{key: "snapshot_duration", kind: promotedInt},
	{key: "event_detail1", kind: promotedInt},
	{key: "native_caret_offset", kind: promotedInt},
	{key: "native_line_start", kind: promotedInt},
	{key: "character_count", kind: promotedInt},
	{key: "selection_start", kind: promotedInt},
	{key: "selection_end", kind: promotedInt},
	{key: "input_timestamp", kind: promotedInt},
	{key: "recent", kind: promotedInt},
	{key: "input_keycode", kind: promotedInt},
	{key: "read_all_index", kind: promotedInt},
	{key: "capture_duration", kind: promotedInt},
	{key: "speech_style", kind: promotedInt},
	{key: "unit", kind: promotedInt},
	{key: "offset", kind: promotedInt},
	{key: "elapsed", kind: promotedInt},
	{key: "duration", kind: promotedInt},
	{key: "stage_duration", kind: promotedInt},
	{key: "captured_nodes", kind: promotedInt},
	{key: "pending_nodes", kind: promotedInt},
	{key: "text_bytes", kind: promotedInt},
}

// promotedValue is one promotedAttrs entry decoded from a record. valid is
// false when the key is absent, JSON null, or holds a different type than
// the column; the value still survives in attrs in every case.
type promotedValue struct {
	text    string
	integer int64
	boolean bool
	valid   bool
}

func decodePromoted(kind promotedKind, raw json.RawMessage) promotedValue {
	if string(raw) == "null" {
		return promotedValue{}
	}
	switch kind {
	case promotedText:
		var value string
		if json.Unmarshal(raw, &value) == nil {
			return promotedValue{text: value, valid: true}
		}
	case promotedInt:
		var value int64
		if json.Unmarshal(raw, &value) == nil {
			return promotedValue{integer: value, valid: true}
		}
	case promotedBool:
		var value bool
		if json.Unmarshal(raw, &value) == nil {
			return promotedValue{boolean: value, valid: true}
		}
	}
	return promotedValue{}
}

// parsedRecord is one formatted log line split into typed columns and the
// remaining attributes as JSON object text.
type parsedRecord struct {
	timestamp time.Time
	level     string
	message   string
	source    string
	function  string
	attrs     string
	promoted  []promotedValue
}

// parseLogRecord splits one NDJSON line produced by Handler.format. The
// formatter emits message, level, source and function first, then any
// record attributes, and time last of all. An attribute may reuse one of
// those names (for example an integer "level" attribute), so the leading
// fields are owned by their first occurrence and time by its last;
// superseded duplicates fall through to attrs. ok is false for lines that
// do not match the formatter's shape, in which case the caller stores the
// raw line instead of dropping it.
func parseLogRecord(line []byte) (record parsedRecord, ok bool) {
	decoder := json.NewDecoder(bytes.NewReader(line))
	token, err := decoder.Token()
	if err != nil {
		return parsedRecord{}, false
	}
	if delim, isDelim := token.(json.Delim); !isDelim || delim != '{' {
		return parsedRecord{}, false
	}
	attrs := map[string]json.RawMessage{}
	seen := map[string]bool{}
	var timeRaw json.RawMessage
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return parsedRecord{}, false
		}
		key, isString := keyToken.(string)
		if !isString {
			return parsedRecord{}, false
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return parsedRecord{}, false
		}
		if key == "time" {
			// The formatter's timestamp comes last; any earlier "time"
			// attribute is demoted to attrs when the real one arrives.
			if timeRaw != nil {
				attrs["time"] = timeRaw
			}
			timeRaw = raw
			continue
		}
		if isReservedLogKey(key) && !seen[key] {
			seen[key] = true
			if !record.setReserved(key, raw) {
				return parsedRecord{}, false
			}
			continue
		}
		attrs[key] = raw
	}
	if _, err := decoder.Token(); err != nil { // closing brace
		return parsedRecord{}, false
	}
	if _, err := decoder.Token(); err != io.EOF { // trailing newline only
		return parsedRecord{}, false
	}
	if !seen["message"] || !seen["level"] || timeRaw == nil {
		return parsedRecord{}, false
	}
	var timeText string
	if err := json.Unmarshal(timeRaw, &timeText); err != nil {
		return parsedRecord{}, false
	}
	parsedTime, err := time.Parse(time.RFC3339Nano, timeText)
	if err != nil {
		return parsedRecord{}, false
	}
	record.timestamp = parsedTime
	if len(attrs) == 0 {
		record.attrs = "{}"
	} else {
		encoded, err := json.Marshal(attrs)
		if err != nil {
			return parsedRecord{}, false
		}
		record.attrs = string(encoded)
	}
	record.promoted = make([]promotedValue, len(promotedAttrs))
	for i, attr := range promotedAttrs {
		if raw, present := attrs[attr.key]; present {
			record.promoted[i] = decodePromoted(attr.kind, raw)
		}
	}
	return record, true
}

func isReservedLogKey(key string) bool {
	switch key {
	case "message", "level", "source", "function":
		return true
	}
	return false
}

func (record *parsedRecord) setReserved(key string, raw json.RawMessage) bool {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return false
	}
	switch key {
	case "message":
		record.message = text
	case "level":
		record.level = text
	case "source":
		record.source = text
	case "function":
		record.function = text
	}
	return true
}

// multiWriter fans each formatted record out to every sink, for example the
// NDJSON file and the DuckDB database at the same time. A failing sink does
// not starve the others; errors are joined and reported to the diagnostics
// loop, which records them like any other write error.
type multiWriter struct {
	writers []DiagnosticsWriter
}

func NewMultiWriter(writers ...DiagnosticsWriter) DiagnosticsWriter {
	live := make([]DiagnosticsWriter, 0, len(writers))
	for _, writer := range writers {
		if writer != nil {
			live = append(live, writer)
		}
	}
	switch len(live) {
	case 0:
		return NewPassthroughWriter(nil)
	case 1:
		return live[0]
	}
	return &multiWriter{writers: live}
}

func (writer *multiWriter) Write(data []byte) (int, error) {
	var joined error
	for _, sink := range writer.writers {
		if _, err := sink.Write(data); err != nil {
			joined = errors.Join(joined, err)
		}
	}
	return len(data), joined
}

func (writer *multiWriter) Cancel() error {
	var joined error
	for _, sink := range writer.writers {
		joined = errors.Join(joined, sink.Cancel())
	}
	return joined
}

func (writer *multiWriter) Close() error {
	var joined error
	for _, sink := range writer.writers {
		joined = errors.Join(joined, sink.Close())
	}
	return joined
}
