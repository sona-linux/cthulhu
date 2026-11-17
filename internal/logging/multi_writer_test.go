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
	"io"
	"strings"
	"testing"
)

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

type shortSink struct{ recordingSink }

func (sink *shortSink) Write(data []byte) (int, error) {
	return len(data) - 1, nil
}

func TestMultiWriterReportsShortWritesAndContinues(t *testing.T) {
	healthy := &recordingSink{}
	writer := NewMultiWriter(&shortSink{}, healthy)
	line := []byte("record\n")
	count, err := writer.Write(line)
	if count != len(line)-1 || !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("Write = %d, %v; want short write", count, err)
	}
	if len(healthy.writes) != 1 || string(healthy.writes[0]) != string(line) {
		t.Fatal("short write prevented delivery to the healthy sink")
	}
}
