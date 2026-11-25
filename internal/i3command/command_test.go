// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package i3command

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"
)

// fakeI3 answers one RUN_COMMAND with reply and reports the command it got.
func fakeI3(t *testing.T, reply string) (string, <-chan string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "i3.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	received := make(chan string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		kind, body, err := read(conn)
		if err != nil || kind != runCommand {
			received <- "bad request"
			return
		}
		received <- string(body)
		_ = write(conn, runCommand, []byte(reply))
	}()
	return path, received
}

func TestBehaviorRunSendsTheCommandAndAcceptsSuccess(t *testing.T) {
	path, received := fakeI3(t, `[{"success":true}]`)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, path, "workspace next"); err != nil {
		t.Fatal(err)
	}
	if got := <-received; got != "workspace next" {
		t.Fatalf("i3 received %q", got)
	}
}

func TestBehaviorRunReportsI3Failure(t *testing.T) {
	path, received := fakeI3(t, `[{"success":false,"error":"No window to focus"}]`)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Run(ctx, path, "focus next"); err == nil {
		t.Fatal("a failed i3 command must return an error")
	}
	if got := <-received; got != "focus next" {
		t.Fatalf("i3 received %q", got)
	}
	if err := Run(ctx, "", "focus next"); err == nil {
		t.Fatal("a missing socket must return an error")
	}
}

func TestEmptyReplyIsNotSuccess(t *testing.T) {
	path, _ := fakeI3(t, `[]`)
	if err := Run(t.Context(), path, "workspace next"); err == nil {
		t.Fatal("empty reply accepted")
	}
}
