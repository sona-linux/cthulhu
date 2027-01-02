// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version.

// This program is distributed in the hope that it will be useful, but WITHOUT
// ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for
// more details.

// You should have received a copy of the GNU General Public License along with
// this program. If not, see <https://www.gnu.org/licenses/gpl-3.0.html>.
package remote

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// orderHandler records interruptions and messages in the order they ran.
type orderHandler struct {
	moduleRecordingHandler
	mutex sync.Mutex
	calls []string
}

func (handler *orderHandler) record(call string) bool {
	handler.mutex.Lock()
	defer handler.mutex.Unlock()
	handler.calls = append(handler.calls, call)
	return true
}

func (handler *orderHandler) CancelSpeech() bool { return handler.record("interrupt") }

func (handler *orderHandler) PresentMessage(message string) bool { return handler.record(message) }

func (handler *orderHandler) RemoteCommand(_, _ string, _ bool) bool {
	return handler.record("interrupt")
}

// Clients such as FastSMRW send an interruption and then the new message
// without waiting for the first reply. Run in any other order, the
// interruption silences the message it was meant to make room for.
func TestNativeClientCallsRunInOrder(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_DBUS_TEST") != "1" {
		t.Skip("set CTHULHU_NATIVE_DBUS_TEST=1 inside a private session bus")
	}
	for _, test := range []struct {
		name      string
		start     func(*slog.Logger, Handler) *Service
		bus       string
		path      dbus.ObjectPath
		iface     string
		speech    dbus.ObjectPath
		interrupt string
		arguments []any
	}{
		{"native", New, BusName, ObjectPath, InterfaceName, SpeechManagerPath, SpeechManagerInterface + ".InterruptSpeech", []any{false}},
		{"Orca", NewOrca, OrcaBusName, OrcaObjectPath, OrcaInterfaceName, modulePath(OrcaObjectPath, "SpeechManager"),
			orcaModuleInterface + ".ExecuteCommand", []any{"InterruptSpeech", false}},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := &orderHandler{}
			service := test.start(slog.New(slog.DiscardHandler), handler)
			if err := service.Start(context.Background()); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { service.Stop(context.Background()) })
			client, err := dbus.ConnectSessionBus()
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			root, speech := client.Object(test.bus, test.path), client.Object(test.bus, test.speech)
			var want []string
			var last *dbus.Call
			for number := range 200 {
				message := fmt.Sprint("message ", number)
				want = append(want, "interrupt", message)
				speech.Go(test.interrupt, 0, nil, test.arguments...)
				// Calls which never reach a handler, or ask for no reply,
				// must not hold up the ones behind them.
				switch number % 5 {
				case 1:
					root.Go(test.iface+".NoSuchMethod", dbus.FlagNoReplyExpected, nil)
				case 2:
					root.Go(test.iface+".PresentMessage", dbus.FlagNoReplyExpected, nil)
				case 3:
					root.Go("org.freedesktop.DBus.Introspectable.Introspect", dbus.FlagNoReplyExpected, nil)
				case 4:
					root.Go("org.freedesktop.DBus.Peer.Ping", dbus.FlagNoReplyExpected, nil)
				}
				flags := dbus.Flags(0)
				if number%2 == 1 {
					flags = dbus.FlagNoReplyExpected
				}
				root.Go(test.iface+".PresentMessage", flags, nil, message)
			}
			last = root.Go(test.iface+".GetVersion", 0, make(chan *dbus.Call, 1))
			select {
			case <-last.Done:
			case <-time.After(10 * time.Second):
				t.Fatal("a call was held up")
			}
			if last.Err != nil {
				t.Fatal(last.Err)
			}
			// Without ordering the last call can finish before earlier ones.
			for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
				handler.mutex.Lock()
				count := len(handler.calls)
				handler.mutex.Unlock()
				if count >= len(want) {
					break
				}
			}
			handler.mutex.Lock()
			defer handler.mutex.Unlock()
			if slices.Equal(handler.calls, want) {
				return
			}
			misplaced := 0
			for index := range min(len(want), len(handler.calls)) {
				if handler.calls[index] != want[index] {
					misplaced++
				}
			}
			t.Fatalf("%d of %d calls ran; %d out of place", len(handler.calls), len(want), misplaced)
		})
	}
}
