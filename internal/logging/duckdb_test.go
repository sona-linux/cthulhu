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
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestParseLogRecordSplitsTypedColumnsAndAttrs(t *testing.T) {
	line := []byte(`{"message":"starting Cthulhu","level":"INFO","source":"/srv/cthulhu/cmd/cthulhu/main.go:201","function":"main.run","pid":259626,"build":{"go_version":"go1.27"},"x11_display_available":true,"time":"2026-11-04T03:58:47.316096257-05:00"}` + "\n")

	record, ok := parseLogRecord(line)
	if !ok {
		t.Fatal("record did not parse")
	}
	if record.message != "starting Cthulhu" || record.level != "INFO" {
		t.Fatalf("message/level = %q/%q", record.message, record.level)
	}
	if record.source != "/srv/cthulhu/cmd/cthulhu/main.go:201" || record.function != "main.run" {
		t.Fatalf("source/function = %q/%q", record.source, record.function)
	}
	wantTime, err := time.Parse(time.RFC3339Nano, "2026-11-04T03:58:47.316096257-05:00")
	if err != nil {
		t.Fatal(err)
	}
	if !record.timestamp.Equal(wantTime) {
		t.Fatalf("timestamp = %v, want %v", record.timestamp, wantTime)
	}
	var attrs map[string]json.RawMessage
	if err := json.Unmarshal([]byte(record.attrs), &attrs); err != nil {
		t.Fatalf("attrs is not a JSON object: %v (%s)", err, record.attrs)
	}
	if string(attrs["pid"]) != "259626" || string(attrs["build"]) != `{"go_version":"go1.27"}` ||
		string(attrs["x11_display_available"]) != "true" {
		t.Fatalf("attrs = %s", record.attrs)
	}
	for _, reserved := range []string{"message", "level", "source", "function", "time"} {
		if _, present := attrs[reserved]; present {
			t.Fatalf("reserved key %q leaked into attrs: %s", reserved, record.attrs)
		}
	}
}

// Some records carry an attribute that reuses a reserved name with a
// different type (an integer heading "level", for example). The formatter
// emits its own level first, so the typed column keeps the string level and
// the attribute lands in attrs.
func TestParseLogRecordDuplicateReservedAttrGoesToAttrs(t *testing.T) {
	line := []byte(`{"message":"document navigation completed","level":"DEBUG","source":"/srv/cthulhu/internal/app/document_review.go:319","function":"example.present","level":3,"role":"heading","time":"2026-11-04T04:01:02.5-05:00"}` + "\n")

	record, ok := parseLogRecord(line)
	if !ok {
		t.Fatal("record did not parse")
	}
	if record.level != "DEBUG" {
		t.Fatalf("level = %q, want DEBUG", record.level)
	}
	var attrs map[string]json.RawMessage
	if err := json.Unmarshal([]byte(record.attrs), &attrs); err != nil {
		t.Fatal(err)
	}
	if string(attrs["level"]) != "3" || string(attrs["role"]) != `"heading"` {
		t.Fatalf("attrs = %s", record.attrs)
	}
}

func TestParseLogRecordRejectsMalformedLines(t *testing.T) {
	for name, line := range map[string]string{
		"empty":            "",
		"not json":         "starting Cthulhu\n",
		"array":            `[{"message":"m"}]` + "\n",
		"missing time":     `{"message":"m","level":"INFO"}` + "\n",
		"missing message":  `{"level":"INFO","time":"2026-11-04T03:58:47Z"}` + "\n",
		"numeric level":    `{"message":"m","level":1,"time":"2026-11-04T03:58:47Z"}` + "\n",
		"bad time":         `{"message":"m","level":"INFO","time":"not-a-time"}` + "\n",
		"trailing garbage": `{"message":"m","level":"INFO","time":"2026-11-04T03:58:47Z"} extra` + "\n",
		"unclosed":         `{"message":"m","level":"INFO"` + "\n",
	} {
		if _, ok := parseLogRecord([]byte(line)); ok {
			t.Errorf("%s: parsed unexpectedly", name)
		}
	}
}

func promotedByKey(record parsedRecord, key string) promotedValue {
	for i, attr := range promotedAttrs {
		if attr.key == key && i < len(record.promoted) {
			return record.promoted[i]
		}
	}
	return promotedValue{}
}

func TestParseLogRecordPromotesTypedAttrs(t *testing.T) {
	line := []byte(`{"message":"received accessibility event","level":"DEBUG","source":"s:1","function":"f","role":"heading","snapshot_duration":12345,"focused":true,"error":null,"selection_start":"3","custom_thing":{"nested":1},"time":"2026-11-04T03:58:47Z"}` + "\n")

	record, ok := parseLogRecord(line)
	if !ok {
		t.Fatal("record did not parse")
	}
	if got := promotedByKey(record, "role"); !got.valid || got.text != "heading" {
		t.Fatalf("role = %+v", got)
	}
	if got := promotedByKey(record, "snapshot_duration"); !got.valid || got.integer != 12345 {
		t.Fatalf("snapshot_duration = %+v", got)
	}
	if got := promotedByKey(record, "focused"); !got.valid || !got.boolean {
		t.Fatalf("focused = %+v", got)
	}
	// JSON null and wrong-typed values stay out of the typed columns but
	// remain in attrs.
	if got := promotedByKey(record, "error"); got.valid {
		t.Fatalf("error = %+v, want invalid for null", got)
	}
	if got := promotedByKey(record, "selection_start"); got.valid {
		t.Fatalf("selection_start = %+v, want invalid for string in int column", got)
	}
	if got := promotedByKey(record, "application"); got.valid {
		t.Fatalf("application = %+v, want invalid when absent", got)
	}
	var attrs map[string]json.RawMessage
	if err := json.Unmarshal([]byte(record.attrs), &attrs); err != nil {
		t.Fatal(err)
	}
	if string(attrs["selection_start"]) != `"3"` || string(attrs["custom_thing"]) != `{"nested":1}` ||
		string(attrs["role"]) != `"heading"` {
		t.Fatalf("attrs lost data: %s", record.attrs)
	}
}

// The formatter emits its timestamp last, after record attributes. An
// attribute also named "time" must land in attrs and never steal the ts
// column or sink the whole record to the fallback row.
func TestParseLogRecordTimeAttrDoesNotStealTimestamp(t *testing.T) {
	for name, attr := range map[string]string{
		"numeric attr": `123`,
		"rfc3339 attr": `"1999-01-01T00:00:00Z"`,
		"garbage attr": `"not-a-time"`,
	} {
		line := []byte(`{"message":"m","level":"INFO","source":"s:1","function":"f","time":` + attr +
			`,"role":"heading","time":"2026-11-04T03:58:47Z"}` + "\n")
		record, ok := parseLogRecord(line)
		if !ok {
			t.Fatalf("%s: record did not parse", name)
		}
		want, err := time.Parse(time.RFC3339Nano, "2026-11-04T03:58:47Z")
		if err != nil {
			t.Fatal(err)
		}
		if !record.timestamp.Equal(want) {
			t.Fatalf("%s: timestamp = %v, want %v", name, record.timestamp, want)
		}
		var attrs map[string]json.RawMessage
		if err := json.Unmarshal([]byte(record.attrs), &attrs); err != nil {
			t.Fatal(err)
		}
		if string(attrs["time"]) != attr {
			t.Fatalf("%s: attrs time = %s, want %s", name, attrs["time"], attr)
		}
		if got := promotedByKey(record, "role"); !got.valid || got.text != "heading" {
			t.Fatalf("%s: promoted role = %+v", name, got)
		}
	}
}

type recordingSink struct {
	writes   [][]byte
	writeErr error
	cancels  int
	closes   int
}

func (sink *recordingSink) Write(data []byte) (int, error) {
	sink.writes = append(sink.writes, append([]byte(nil), data...))
	return len(data), sink.writeErr
}

func (sink *recordingSink) Cancel() error { sink.cancels++; return nil }
func (sink *recordingSink) Close() error  { sink.closes++; return nil }

func TestMultiWriterFansOutDespiteFailure(t *testing.T) {
	failing := &recordingSink{writeErr: errors.New("sink failed")}
	healthy := &recordingSink{}
	writer := NewMultiWriter(failing, healthy)

	line := []byte("{\"message\":\"m\"}\n")
	if _, err := writer.Write(line); err == nil || !strings.Contains(err.Error(), "sink failed") {
		t.Fatalf("Write error = %v", err)
	}
	if len(failing.writes) != 1 || len(healthy.writes) != 1 {
		t.Fatalf("writes = %d/%d, want both sinks served", len(failing.writes), len(healthy.writes))
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if failing.closes != 1 || healthy.closes != 1 {
		t.Fatalf("closes = %d/%d", failing.closes, healthy.closes)
	}
}

func TestMultiWriterPassesThroughSingleSink(t *testing.T) {
	sink := &recordingSink{}
	if got := NewMultiWriter(sink); got != DiagnosticsWriter(sink) {
		t.Fatalf("single sink wrapped: %T", got)
	}
	if got := NewMultiWriter(); got == nil {
		t.Fatal("empty multi writer is nil")
	}
}
