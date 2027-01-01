// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A list which refills itself while shown sends selection claims for every
// row it removes. They are new to the reader each time, and must neither be
// captured one by one nor make later refreshes slower.
func TestNativeTimelineRefresh(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_TIMELINE_REFRESH") != "1" {
		t.Skip("requires private Xorg/AT-SPI session")
	}
	rounds := 20
	if value, err := strconv.Atoi(os.Getenv("CTHULHU_TIMELINE_ROUNDS")); err == nil {
		rounds = value
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	adapter := New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer adapter.Stop(context.Background())
	command := exec.CommandContext(ctx, "/usr/bin/python3", "../../tests/gtk_timeline_refresh.py")
	input, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { input.Close(); command.Process.Kill(); command.Wait() })
	line, err := bufio.NewReader(output).ReadString('\n')
	fields := strings.Fields(line)
	if err != nil || len(fields) != 2 || fields[0] != "ready" {
		t.Fatalf("fixture readiness: %q, %v", line, err)
	}
	if output, err := exec.CommandContext(ctx, "xdotool", "windowfocus", "--sync", fields[1]).CombinedOutput(); err != nil {
		t.Fatalf("focus: %s, %v", output, err)
	}
	type seen struct{ events, dead, selections, row int }
	// run reads every event up to the marker which ends the command. row
	// counts events showing the wanted row.
	run := func(command, name string) (result seen) {
		t.Helper()
		fmt.Fprintln(input, command)
		for {
			select {
			case event := <-adapter.Events():
				result.events++
				if event.Type != DefunctStateEvent && (event.Source.Role == "invalid" || event.Source.Defunct) {
					result.dead++
				}
				if event.Type == SelectionChangedEvent {
					result.selections++
				}
				if event.Source.Name == name && event.Source.GUITable && !event.ForegroundMismatch {
					result.row++
				}
				if event.Type == TextInsertedEvent && event.Payload == "Done "+command {
					return result
				}
			case <-ctx.Done():
				t.Fatalf("%q did not end: %v; %+v", command, ctx.Err(), result)
			}
		}
	}
	for round := 0; round < rounds; round++ {
		label := fmt.Sprint("Round", round)
		start := time.Now()
		refresh := run(fmt.Sprint("fill ", label, " 800"), label+" post 0")
		refreshed := time.Since(start)
		start = time.Now()
		arrow := run("select 1", label+" post 1")
		arrowed := time.Since(start)
		// Switching timelines refills the list while another control has focus.
		run("focus other", "")
		start = time.Now()
		background := run(fmt.Sprint("fill ", label, "b 800"), "")
		switched := time.Since(start)
		returned := run("focus list", label+"b post 0")
		status, _ := os.ReadFile("/proc/self/statm")
		pages, _ := strconv.Atoi(strings.Fields(string(status))[1])
		t.Logf("round %d: refresh %v %+v; arrow %v; refresh without focus %v %+v; %d MB", round,
			refreshed.Round(time.Millisecond), refresh, arrowed.Round(time.Millisecond),
			switched.Round(time.Millisecond), background, pages*os.Getpagesize()>>20)
		if refresh.row == 0 || arrow.row == 0 || returned.row == 0 {
			t.Errorf("the selected row was not reported: refresh %+v, arrow %+v, return %+v", refresh, arrow, returned)
		}
		if refresh.events > 40 || background.events > 40 {
			t.Errorf("removed rows were captured one by one: refresh %+v, without focus %+v", refresh, background)
		}
	}
}
