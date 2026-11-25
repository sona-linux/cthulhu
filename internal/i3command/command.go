// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

// Package i3command sends window-management commands to i3 on behalf of the
// user, such as touch desktop navigation. It is separate from i3ipc, which
// only observes i3. Each command uses its own short connection.
package i3command

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

const (
	runCommand = 0
	maxReply   = 1 << 20
	timeout    = 2 * time.Second
)

// Run sends one i3 command, such as "workspace next", and reports failure.
func Run(ctx context.Context, path, command string) error {
	if path == "" {
		return errors.New("i3 socket unavailable")
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", path)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	if err := write(conn, runCommand, []byte(command)); err != nil {
		return err
	}
	kind, body, err := read(conn)
	if err != nil {
		return err
	}
	if kind != runCommand {
		return fmt.Errorf("unexpected i3 reply type %d", kind)
	}
	var replies []struct {
		Success bool   `json:"success"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(body, &replies); err != nil {
		return fmt.Errorf("i3 reply: %w", err)
	}
	if len(replies) == 0 {
		return errors.New("empty i3 command reply")
	}
	for _, reply := range replies {
		if !reply.Success {
			return fmt.Errorf("i3 %q: %s", command, reply.Error)
		}
	}
	return nil
}

func write(w io.Writer, kind uint32, body []byte) error {
	header := make([]byte, 14, 14+len(body))
	copy(header, "i3-ipc")
	binary.NativeEndian.PutUint32(header[6:10], uint32(len(body)))
	binary.NativeEndian.PutUint32(header[10:], kind)
	_, err := w.Write(append(header, body...))
	return err
}

func read(r io.Reader) (uint32, []byte, error) {
	var header [14]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	if string(header[:6]) != "i3-ipc" {
		return 0, nil, errors.New("invalid i3 magic")
	}
	size := binary.NativeEndian.Uint32(header[6:10])
	if size > maxReply {
		return 0, nil, errors.New("i3 reply too large")
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, nil, err
	}
	return binary.NativeEndian.Uint32(header[10:]), body, nil
}
