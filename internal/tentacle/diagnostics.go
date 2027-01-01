// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
)

// SetLogger configures diagnostics for subsequently started sessions.
func (manager *Manager) SetLogger(logger *slog.Logger) {
	manager.mutex.Lock()
	defer manager.mutex.Unlock()
	manager.logger = logger
}

func (session *Session) log(message string, args ...any) {
	if session.logger != nil {
		fields := []any{"tentacle", session.spec.ID, "session", session.identity}
		session.logger.Debug(message, append(fields, args...)...)
	}
}

// Error strings can contain paths or extension-controlled text. Classify them
// without copying that text into host diagnostics.
func diagnosticError(err error) string {
	if err == nil {
		return "none"
	}
	for _, item := range []struct {
		err  error
		name string
	}{
		{context.DeadlineExceeded, "timeout"}, {context.Canceled, "cancelled"},
		{ErrProtocol, "protocol"}, {ErrLimit, "limit"}, {ErrExited, "exited"},
		{ErrDisabled, "disabled"}, {ErrPermission, "permission"}, {ErrBusy, "capacity"},
		{ErrUnavailable, "unavailable"}, {ErrSupervision, "supervision"}, {ErrContainment, "containment"},
	} {
		if errors.Is(err, item.err) {
			return item.name
		}
	}
	var rpc *RPCError
	if errors.As(err, &rpc) {
		return "rpc"
	}
	return "other"
}

func diagnosticOperation(method string) string {
	switch method {
	case "remote.open", "remote.close", "remote.heartbeat", "remote.present", "remote.key", "remote.focus", "remote.braille", "assistant.pause":
		return method
	default:
		return "other"
	}
}

// Stderr remains untrusted. Only this bounded, versioned vocabulary is admitted;
// ordinary stderr, credentials, server text and malformed records are discarded.
// Fields are reported as child claims, never interpreted as host events.
type childDiagnostic struct {
	Operation string `json:"operation,omitempty"`
	Version   int    `json:"cthulhu_diagnostic"`
	Epoch     uint64 `json:"epoch"`
	Phase     string `json:"phase"`
	Reason    string `json:"reason"`
	ElapsedMS int64  `json:"elapsed_ms"`
}

type diagnosticWriter struct {
	session  *Session
	line     []byte
	overflow bool
}

func (writer *diagnosticWriter) Write(data []byte) (int, error) {
	for _, b := range data {
		if b == '\n' {
			if !writer.overflow {
				writer.record()
			}
			writer.line = writer.line[:0]
			writer.overflow = false
		} else if len(writer.line) < 1024 {
			writer.line = append(writer.line, b)
		} else {
			writer.overflow = true
		}
	}
	return len(data), nil
}

func (writer *diagnosticWriter) record() {
	var d childDiagnostic
	if decodeStrict(json.RawMessage(writer.line), &d) != nil || d.Version != 1 || d.ElapsedMS < 0 {
		return
	}
	if d.Operation != "" && diagnosticOperation(d.Operation) == "other" {
		return
	}
	if !slices.Contains([]string{"diagnostics", "opening", "connecting", "waiting", "ready", "stopping", "closed", "failed", "relay-read", "relay-write", "relay-message", "reader-call", "keyboard", "event-stream"}, d.Phase) {
		return
	}
	if !slices.Contains([]string{"none", "requested", "cancelled", "timeout", "closed", "network", "trust", "protocol", "limit", "peer", "lease", "keyboard", "state", "stale", "other"}, d.Reason) {
		return
	}
	writer.session.log("tentacle child diagnostic", "epoch", d.Epoch, "phase", d.Phase, "operation", d.Operation, "reason", d.Reason, "elapsed_ms", d.ElapsedMS)
}
