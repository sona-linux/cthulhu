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
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

type changingHandler struct {
	recordingHandler
	speaking atomic.Bool
	changes  chan struct{}
}

func (handler *changingHandler) IsSpeaking() bool                 { return handler.speaking.Load() }
func (handler *changingHandler) SpeakingChanges() <-chan struct{} { return handler.changes }

func (handler *changingHandler) set(speaking bool) {
	handler.speaking.Store(speaking)
	handler.changes <- struct{}{}
}

func startedService(t *testing.T, handler Handler) (*Service, *fakeConnection) {
	t.Helper()
	fake := &fakeConnection{requestReply: dbus.RequestNameReplyPrimaryOwner, releaseReply: dbus.ReleaseNameReplyReleased}
	service := newService(slog.New(slog.DiscardHandler), handler, func() (connection, error) { return fake, nil })
	if err := service.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.Stop(context.Background()) })
	return service, fake
}

func waitForSignals(t *testing.T, connection *fakeConnection, want []string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		connection.mutex.Lock()
		got := append([]string(nil), connection.signals...)
		connection.mutex.Unlock()
		if len(got) == len(want) {
			for index := range want {
				if got[index] != want[index] {
					t.Fatalf("signals = %q, want %q", got, want)
				}
			}
			return
		}
		if len(got) > len(want) || time.Now().After(deadline) {
			t.Fatalf("signals = %q, want %q", got, want)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestServiceEmitsOnlySpeechChanges(t *testing.T) {
	handler := &changingHandler{changes: make(chan struct{}, 1)}
	_, connection := startedService(t, handler)
	signal := string(ObjectPath) + " " + InterfaceName + "." + SpeakingChangedSignal
	handler.set(true)
	waitForSignals(t, connection, []string{signal + "[true]"})
	handler.set(true) // A wake without a change sends nothing.
	handler.set(false)
	waitForSignals(t, connection, []string{signal + "[true]", signal + "[false]"})
	introspection := serviceInterface(InterfaceName, false, handler)
	if len(introspection.Signals) != 1 || introspection.Signals[0].Name != SpeakingChangedSignal {
		t.Fatalf("signals not advertised: %+v", introspection.Signals)
	}
	if len(serviceInterface(InterfaceName, false, &recordingHandler{}).Signals) != 0 ||
		len(serviceInterface(OrcaInterfaceName, true, handler).Signals) != 0 {
		t.Fatal("signal advertised without an emitter")
	}
}

// An emitted state and accepted text must not interleave: while a signal is
// being sent, SpeakText waits, so its reply follows that signal.
func TestSpeakTextWaitsForSignalInProgress(t *testing.T) {
	handler := &changingHandler{recordingHandler: recordingHandler{result: true}, changes: make(chan struct{}, 1)}
	service, _ := startedService(t, handler)
	service.speechOrder.Lock()
	done := make(chan struct{})
	go func() {
		service.endpoint.SpeakText(":1.7", "Text", false)
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("SpeakText ran while a signal was being sent")
	case <-time.After(50 * time.Millisecond):
	}
	service.speechOrder.Unlock()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("SpeakText did not resume")
	}
}

func TestServiceRemembersAuthorizedSenders(t *testing.T) {
	handler := &changingHandler{changes: make(chan struct{}, 1)}
	service, connection := startedService(t, handler)
	for range 3 {
		if _, err := service.endpoint.IsSpeaking(":1.7"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.endpoint.IsSpeaking(":1.8"); err != nil {
		t.Fatal(err)
	}
	connection.mutex.Lock()
	calls := connection.uidCalls
	connection.mutex.Unlock()
	if calls != 2 {
		t.Fatalf("UnixUser calls = %d, want one per sender", calls)
	}
}

func TestNativeSessionBusSpeakingChanged(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_DBUS_TEST") != "1" {
		t.Skip("set CTHULHU_NATIVE_DBUS_TEST=1 inside a private session bus")
	}
	handler := &changingHandler{changes: make(chan struct{}, 1)}
	service := New(slog.New(slog.DiscardHandler), handler)
	if err := service.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { service.Stop(context.Background()) })
	client, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatalf("connect client: %v", err)
	}
	defer client.Close()
	var xml string
	if err := client.Object(BusName, ObjectPath).Call("org.freedesktop.DBus.Introspectable.Introspect", 0).Store(&xml); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(xml, `signal name="SpeakingChanged"`) {
		t.Fatalf("SpeakingChanged not advertised: %s", xml)
	}
	if err := client.AddMatchSignal(dbus.WithMatchSender(BusName), dbus.WithMatchMember(SpeakingChangedSignal)); err != nil {
		t.Fatal(err)
	}
	signals := make(chan *dbus.Signal, 4)
	client.Signal(signals)
	for _, want := range []bool{true, false} {
		handler.set(want)
		select {
		case signal := <-signals:
			if signal.Name != InterfaceName+"."+SpeakingChangedSignal || len(signal.Body) != 1 || signal.Body[0] != want {
				t.Fatalf("signal = %+v, want %v", signal, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no SpeakingChanged(%v)", want)
		}
	}
}
