package tentacle

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

func TestDiagnosticStreamBoundsAndPrivacy(t *testing.T) {
	var output bytes.Buffer
	session := &Session{logger: slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug})), identity: "fixture"}
	writer := &diagnosticWriter{session: session}
	good := `{"cthulhu_diagnostic":1,"epoch":3,"phase":"relay-read","reason":"timeout","elapsed_ms":42}` + "\n"
	for _, bad := range []string{
		"private stderr\n", strings.Repeat("x", 2048) + "\n",
		strings.Replace(good, `"timeout"`, `"private secret"`, 1),
		strings.Replace(good, `"elapsed_ms":42`, `"elapsed_ms":42,"secret":"private"`, 1),
	} {
		_, _ = writer.Write([]byte(bad))
	}
	if output.Len() != 0 {
		t.Fatalf("untrusted text admitted: %s", output.String())
	}
	for _, b := range []byte(good) {
		_, _ = writer.Write([]byte{b})
	}
	if strings.Count(output.String(), "tentacle child diagnostic") != 1 || !strings.Contains(output.String(), `"epoch":3`) {
		t.Fatal(output.String())
	}
}

func TestRemoteLifecycleDiagnosticsOmitAuthorityTokens(t *testing.T) {
	var output bytes.Buffer
	manager := test_manager(t, DefaultLimits(), nil)
	manager.SetLogger(slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug})))
	// Exercise the real lease lifecycle with a logger attached, without a child.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session := &Session{manager: manager, logger: manager.logger, identity: "fixture", state: Active, ctx: ctx, outputContext: ctx,
		spec: Spec{SessionEvents: true, RemoteGrants: []string{"remote-present"}}, outbound: make(chan outgoing, 16)}
	action, err := session.AuthorizeRemote("controller", []string{"remote-present"})
	if err != nil {
		t.Fatal(err)
	}
	params := tentaclewire.RemoteOpen{Action: action.Action, Epoch: action.Epoch, Role: action.Role, Grants: action.Grants}
	session.mutex.Lock()
	raw, _ := json.Marshal(params)
	value, failure := session.remote_call_locked("remote.open", raw)
	session.mutex.Unlock()
	if failure != nil {
		t.Fatal(failure)
	}
	lease := value.(tentaclewire.RemoteLease)
	session.RevokeRemote()
	logs := output.String()
	for _, want := range []string{"remote authorized", "remote lease opened", "remote revoked", `"reason":"local"`} {
		if !strings.Contains(logs, want) {
			t.Fatalf("missing %s: %s", want, logs)
		}
	}
	for _, secret := range []string{action.Action, lease.Lease} {
		if strings.Contains(logs, secret) {
			t.Fatal("authority token logged")
		}
	}
}
