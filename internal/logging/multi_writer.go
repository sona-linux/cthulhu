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
)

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
	written := len(data)
	for _, sink := range writer.writers {
		count, err := sink.Write(data)
		written = min(written, count)
		if count != len(data) && err == nil {
			err = io.ErrShortWrite
		}
		if err != nil {
			joined = errors.Join(joined, err)
		}
	}
	return written, joined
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
