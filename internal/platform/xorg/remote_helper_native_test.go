// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package xorg

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/remoteinput"
)

func TestNativeRemoteKeyHelperSupervisor(t *testing.T) {
	for _, cancellation := range []string{"explicit", "lease-context"} {
		t.Run(cancellation, func(t *testing.T) {
			remoteNativeThread(t)
			path := os.Getenv("CTHULHU_REMOTE_INPUT_HELPER")
			supervisor, err := remoteinput.NewSupervisor(path)
			if err != nil {
				t.Fatal(err)
			}
			probe := remoteNativeTarget(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			client, err := supervisor.Start(ctx, 71)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { client.Cancel(); client.Wait() }()
			codes := make([]uint16, 0, 2)
			for _, name := range []string{"Shift_L", "Control_R"} {
				code, err := probe.backend.Resolve(name)
				if err != nil {
					t.Fatal(err)
				}
				codes = append(codes, code)
				if err := client.Apply(t.Context(), name, true); err != nil {
					t.Fatal(err)
				}
				remoteNativeHeld(t, probe, code, true)
			}
			if _, err := supervisor.Start(t.Context(), 72); !errors.Is(err, remoteinput.ErrUnavailable) {
				t.Fatal("active native helper replaced", err)
			}
			if cancellation == "explicit" {
				client.Cancel()
			} else {
				cancel()
			}
			if err := client.Wait(); err != nil {
				t.Fatal("native cleanup not confirmed", err)
			}
			for _, code := range codes {
				remoteNativeHeld(t, probe, code, false)
			}
			replacement, err := supervisor.Start(t.Context(), 72)
			if err != nil {
				t.Fatal("confirmed cleanup blocked fresh owner", err)
			}
			defer func() { replacement.Cancel(); replacement.Wait() }()
			client.Cancel()
			if err := replacement.Apply(t.Context(), "Shift_L", true); err != nil {
				t.Fatal("old owner cancellation affected replacement", err)
			}
			remoteNativeHeld(t, probe, codes[0], true)
			replacement.Cancel()
			if err := replacement.Wait(); err != nil {
				t.Fatal(err)
			}
			remoteNativeHeld(t, probe, codes[0], false)
		})
	}
}

// The writer owns both write ends exclusively. The supervising test owns the
// helper process so it can observe cleanup and reap it after writer SIGKILL.
func TestNativeRemoteKeyControlWriter(t *testing.T) {
	if os.Args[len(os.Args)-1] != "remote-key-control-writer" {
		return
	}
	if os.Getenv("CTHULHU_NATIVE_REMOTE_KEYS") != "1" {
		os.Exit(1)
	}
	control := os.NewFile(3, "private-control-writer")
	lifetime := os.NewFile(4, "private-lifetime-writer")
	_, err := io.Copy(control, os.Stdin)
	control.Close()
	lifetime.Close()
	if err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

type nativeHelper struct {
	writer, helper         *exec.Cmd
	input                  io.WriteCloser
	output                 io.ReadCloser
	writerDone, helperDone chan struct{}
	writerErr, helperErr   error
	stopped                bool
	stderr                 bytes.Buffer
	probe                  *remoteKeyTarget
	shift, control         uint16
}

func startNativeHelper(t *testing.T) *nativeHelper {
	t.Helper()
	path := os.Getenv("CTHULHU_REMOTE_INPUT_HELPER")
	if path == "" {
		t.Fatal("requires helper built by private native_remote_keys.py")
	}
	probe := remoteNativeTarget(t)
	shift, err := probe.backend.Resolve("Shift_L")
	if err != nil {
		t.Fatal(err)
	}
	controlCode, err := probe.backend.Resolve("Control_R")
	if err != nil {
		t.Fatal(err)
	}
	keyRead, keyWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer keyRead.Close()
	defer keyWrite.Close()
	lifeRead, lifeWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer lifeRead.Close()
	defer lifeWrite.Close()
	f := &nativeHelper{probe: probe, shift: shift, control: controlCode,
		writerDone: make(chan struct{}), helperDone: make(chan struct{})}
	f.helper = exec.Command(path)
	f.helper.Stdin = keyRead
	f.helper.ExtraFiles = []*os.File{lifeRead}
	f.helper.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	f.helper.Stderr = &f.stderr
	ackRead, ackWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer ackWrite.Close()
	t.Cleanup(func() { ackRead.Close() })
	// Wait must not close the read end before the final cleanup ACK is read.
	// A caller-owned pipe retains buffered records after helper process exit.
	f.output, f.helper.Stdout = ackRead, ackWrite
	if err := f.helper.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { f.helperErr = f.helper.Wait(); close(f.helperDone) }()
	t.Cleanup(func() {
		if f.writer != nil && f.writer.Process != nil {
			if f.stopped {
				f.writer.Process.Signal(syscall.SIGCONT)
			}
			f.input.Close()
			select {
			case <-f.writerDone:
			case <-time.After(5 * time.Second):
				f.writer.Process.Kill()
				<-f.writerDone
			}
		}
		select {
		case <-f.helperDone:
		default:
			f.helper.Process.Signal(syscall.SIGTERM)
			select {
			case <-f.helperDone:
			case <-time.After(5 * time.Second):
				f.helper.Process.Kill()
				<-f.helperDone
				t.Error("private helper did not complete cleanup on termination")
			}
		}
		f.output.Close()
		// Emergency teardown for a failing fixture only, on this private Xvfb
		// server after both processes exited. These codes are fixture-owned.
		for _, code := range []uint16{f.shift, f.control} {
			if held, err := probe.backend.Held(code); err == nil && held {
				probe.backend.Set(code, false)
				t.Error("helper left a fixture key held")
			}
		}
	})
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f.writer = exec.Command(executable, "-test.run=^TestNativeRemoteKeyControlWriter$", "--", "remote-key-control-writer")
	f.writer.ExtraFiles = []*os.File{keyWrite, lifeWrite}
	f.writer.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	f.input, err = f.writer.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.writer.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { f.writerErr = f.writer.Wait(); close(f.writerDone) }()
	writerGroup, err := syscall.Getpgid(f.writer.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	helperGroup, err := syscall.Getpgid(f.helper.Process.Pid)
	if err != nil || writerGroup == helperGroup || helperGroup != f.helper.Process.Pid {
		t.Fatal("input helper was not isolated from its writer process group")
	}
	// The epoch travels as the first frame over the control pipe, never argv.
	f.send(t, remoteinput.Operation{Kind: remoteinput.Hello, Epoch: 7})
	// Deferred closes now remove every supervisor copy of both write ends.
	return f
}

func (f *nativeHelper) ack(t *testing.T) remoteinput.Ack {
	t.Helper()
	result := make(chan remoteinput.Ack, 1)
	go func() {
		frame := make([]byte, remoteinput.AckSize)
		if _, err := io.ReadFull(f.output, frame); err != nil {
			result <- remoteinput.Ack{}
			return
		}
		ack, _ := remoteinput.DecodeAck(frame)
		result <- ack
	}()
	select {
	case ack := <-result:
		if ack.Kind == 0 || ack.Epoch != 7 {
			t.Fatal("missing or invalid native helper acknowledgement")
		}
		return ack
	case <-time.After(5 * time.Second):
		t.Fatal("private helper acknowledgement timed out")
		return remoteinput.Ack{}
	}
}

func (f *nativeHelper) send(t *testing.T, operation remoteinput.Operation) {
	t.Helper()
	frame, err := remoteinput.EncodeOperation(operation)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.input.Write(frame); err != nil {
		t.Fatal(err)
	}
}

func (f *nativeHelper) hold(t *testing.T) {
	t.Helper()
	if ack := f.ack(t); ack.Kind != remoteinput.Ready {
		t.Fatal("helper did not become ready")
	}
	for index, name := range []string{"Shift_L", "Control_R"} {
		f.send(t, remoteinput.Operation{Kind: remoteinput.Down, Epoch: 7, Sequence: uint64(index + 1), Name: name})
		if ack := f.ack(t); ack.Kind != remoteinput.Accepted || ack.Sequence != uint64(index+1) {
			t.Fatal("helper did not apply its owned modifier", ack)
		}
	}
	remoteNativeHeld(t, f.probe, f.shift, true)
	remoteNativeHeld(t, f.probe, f.control, true)
}

func (f *nativeHelper) exited(t *testing.T, success bool) {
	t.Helper()
	select {
	case <-f.helperDone:
		if (f.helperErr == nil) != success {
			t.Fatalf("unexpected native helper exit: %v; diagnostics: %s", f.helperErr, f.stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("native helper process did not exit")
	}
	remoteNativeHeld(t, f.probe, f.shift, false)
	remoteNativeHeld(t, f.probe, f.control, false)
}

func TestNativeRemoteKeyHelperRetirement(t *testing.T) {
	for _, reason := range []string{"close", "writer-kill", "writer-stop", "signal", "replay", "epoch"} {
		t.Run(reason, func(t *testing.T) {
			remoteNativeThread(t)
			f := startNativeHelper(t)
			f.hold(t)
			wantReason, success := remoteinput.ReasonClose, true
			switch reason {
			case "close":
				f.send(t, remoteinput.Operation{Kind: remoteinput.Close, Epoch: 7, Sequence: 3})
			case "writer-kill":
				if err := f.writer.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				wantReason = remoteinput.ReasonEOF
			case "writer-stop":
				if err := f.writer.Process.Signal(syscall.SIGSTOP); err != nil {
					t.Fatal(err)
				}
				f.stopped = true
				wantReason, success = remoteinput.ReasonExpired, false
			case "signal":
				// A partial key frame cannot delay the independent signal path.
				if _, err := f.input.Write([]byte{remoteinput.Version}); err != nil {
					t.Fatal(err)
				}
				if err := f.helper.Process.Signal(syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
				wantReason = remoteinput.ReasonCancelled
			case "replay":
				f.send(t, remoteinput.Operation{Kind: remoteinput.Heartbeat, Epoch: 7, Sequence: 2})
				wantReason, success = remoteinput.ReasonProtocol, false
			case "epoch":
				f.send(t, remoteinput.Operation{Kind: remoteinput.Heartbeat, Epoch: 8, Sequence: 3})
				wantReason, success = remoteinput.ReasonProtocol, false
			}
			if ack := f.ack(t); ack.Kind != remoteinput.Closed || ack.Reason != wantReason || ack.CleanupFailed {
				t.Fatal("helper retirement did not confirm native cleanup", ack)
			}
			f.exited(t, success)
		})
	}
}

func TestNativeRemoteKeyHelperHeartbeats(t *testing.T) {
	remoteNativeThread(t)
	f := startNativeHelper(t)
	f.hold(t)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for sequence := uint64(3); sequence <= 10; sequence++ {
		<-ticker.C // Four seconds exceeds the initial three-second lifetime.
		f.send(t, remoteinput.Operation{Kind: remoteinput.Heartbeat, Epoch: 7, Sequence: sequence})
		if ack := f.ack(t); ack.Kind != remoteinput.Accepted || ack.Sequence != sequence {
			t.Fatal("healthy heartbeat failed to retain the helper", ack)
		}
	}
	f.send(t, remoteinput.Operation{Kind: remoteinput.Close, Epoch: 7, Sequence: 11})
	if ack := f.ack(t); ack.Kind != remoteinput.Closed || ack.CleanupFailed {
		t.Fatal("healthy helper did not clean up")
	}
	f.exited(t, true)
}

func TestNativeRemoteKeyHelperBlockedOutput(t *testing.T) {
	remoteNativeThread(t)
	f := startNativeHelper(t)
	f.hold(t)
	// Fill the actual inherited stdout pipe and bounded acknowledgement queue.
	// The helper must release its keys and close both pollable pipe directions.
	writesDone := make(chan error, 1)
	go func() {
		for sequence := uint64(3); sequence < 20000; sequence++ {
			frame, _ := remoteinput.EncodeOperation(remoteinput.Operation{Kind: remoteinput.Heartbeat, Epoch: 7, Sequence: sequence})
			if _, err := f.input.Write(frame); err != nil {
				writesDone <- err
				return
			}
		}
		writesDone <- nil
	}()
	f.exited(t, false)
	select {
	case err := <-writesDone:
		if err == nil {
			t.Fatal("helper accepted unbounded output without acknowledgement consumption")
		}
	case <-time.After(5 * time.Second):
		f.input.Close()
		t.Fatal("helper exit left the private writer blocked")
	}
}
