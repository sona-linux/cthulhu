// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package notificationui

import (
	"fmt"
	"os"
	"runtime"
	"testing"
)

func TestNotificationSingleLine(t *testing.T) {
	for _, test := range []struct{ text, want string }{
		{"Mail\n\nNew message\r\nFrom a friend\t ", "Mail New message From a friend"},
		{"Alpha\u2028Beta\u2029Gamma", "Alpha Beta Gamma"},
		{"One notification", "One notification"},
		{"", ""},
	} {
		if got := entryLine(Entry{Message: test.text}); got != test.want {
			t.Errorf("entryLine(%q) = %q, want %q", test.text, got, test.want)
		}
	}
	for _, entry := range []Entry{
		{Message: "Mail", Received: "1 minute ago"},
		{Message: "Mail\n", Received: "1\tminute ago"},
	} {
		if got := entryLine(entry); got != "Mail, 1 minute ago" {
			t.Errorf("entryLine(%+v) = %q", entry, got)
		}
	}
	if got := entryLine(Entry{Received: "1 minute ago"}); got != "1 minute ago" {
		t.Errorf("time-only entry = %q", got)
	}
}

// This measures GTK work for a full history, excluding daemon and pipe latency.
// Run only on a private display and accessibility bus.
func BenchmarkNotificationSelection(b *testing.B) {
	if os.Getenv("CTHULHU_NATIVE_NOTIFICATIONS") != "1" {
		b.Skip("requires private notification UI session")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	response := Response{Title: "Notifications", Selected: "0"}
	for index := range 55 {
		response.Entries = append(response.Entries, Entry{
			ID: fmt.Sprint(index), Message: fmt.Sprintf("Notification %d", index), Received: "1 minute ago",
		})
	}
	if err := initialize(response); err != nil {
		b.Fatal(err)
	}
	defer closeWindow()
	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		updateSelection(response, response.Entries[index%len(response.Entries)].ID)
	}
}
