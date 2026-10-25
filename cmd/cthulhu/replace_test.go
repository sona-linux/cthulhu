// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/remote"
	"git.stormux.org/storm/cthulhu/internal/sessionbus"
	"github.com/godbus/dbus/v5"
)

func TestReplaceHelper(t *testing.T) {
	if os.Getenv("CTHULHU_REPLACE_HELPER") != "1" {
		return
	}
	connection, err := sessionbus.Connect(nil, "replacement-test-reader")
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	reply, err := connection.RequestName(remote.BusName, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("own reader bus name: %v, %v", reply, err)
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM)
	defer signal.Stop(signals)
	fmt.Println("READY")
	<-signals
}

func TestReplaceRunningNative(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_REPLACE") != "1" {
		t.Skip("requires isolated session bus")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := replaceRunning(ctx); err != nil {
		t.Fatalf("replace with no reader: %v", err)
	}
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestReplaceHelper$")
	command.Env = append(os.Environ(), "CTHULHU_REPLACE_HELPER=1")
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if command.ProcessState == nil {
			command.Process.Kill()
			command.Wait()
		}
	}()
	ready := make(chan bool, 1)
	go func() {
		scanner := bufio.NewScanner(output)
		for scanner.Scan() {
			if scanner.Text() == "READY" {
				ready <- true
				return
			}
		}
		ready <- false
	}()
	select {
	case started := <-ready:
		if !started {
			t.Fatal("helper did not claim bus name")
		}
	case <-ctx.Done():
		t.Fatal("helper did not claim bus name")
	}
	if err := replaceRunning(ctx); err != nil {
		t.Fatal(err)
	}
	if state, _, err := processIdentity(command.Process.Pid); !os.IsNotExist(err) && (err != nil || state != "Z") {
		t.Fatalf("replacement returned before reader exit: state=%q, error=%v", state, err)
	}
	if err := command.Wait(); err != nil {
		t.Fatalf("running reader did not exit cleanly: %v", err)
	}
	if err := replaceRunning(ctx); err != nil {
		t.Fatalf("replace after reader exit: %v", err)
	}
}
