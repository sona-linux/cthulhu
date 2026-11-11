// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package wayland

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
	"github.com/godbus/dbus/v5"
)

type MonitorSnapshot struct {
	modifiers         []uint32
	grabs             []keyGrab
	watching, grabbed bool
	client            string
}

// FakeKeyboardMonitor verifies the real D-Bus wire contract without pretending
// to prove physical key suppression by a compositor.
type FakeKeyboardMonitor struct {
	connection      *dbus.Conn
	mutex           sync.Mutex
	state           MonitorSnapshot
	changes         chan MonitorSnapshot
	rejectNext      bool
	rejectWatch     bool
	failGrabNext    bool
	grabDelay       time.Duration
	grabStarted     chan struct{}
	grabCalls       int
	ungrabCalls     int
	setKeyGrabCalls int
}

func (monitor *FakeKeyboardMonitor) publish() {
	copy := monitor.state
	copy.modifiers = append([]uint32(nil), copy.modifiers...)
	copy.grabs = append([]keyGrab(nil), copy.grabs...)
	monitor.changes <- copy
}

func (monitor *FakeKeyboardMonitor) WatchKeyboard(sender dbus.Sender) *dbus.Error {
	monitor.mutex.Lock()
	defer monitor.mutex.Unlock()
	if monitor.rejectWatch {
		return dbus.NewError("org.freedesktop.DBus.Error.AccessDenied", []any{"watch denied"})
	}
	monitor.state.client, monitor.state.watching = string(sender), true
	monitor.publish()
	return nil
}
func (monitor *FakeKeyboardMonitor) UnwatchKeyboard() *dbus.Error {
	monitor.mutex.Lock()
	defer monitor.mutex.Unlock()
	monitor.state.watching = false
	monitor.publish()
	return nil
}
func (monitor *FakeKeyboardMonitor) GrabKeyboard() *dbus.Error {
	monitor.mutex.Lock()
	monitor.grabCalls++
	failApplied, delay, started := monitor.failGrabNext, monitor.grabDelay, monitor.grabStarted
	monitor.failGrabNext = false
	monitor.mutex.Unlock()
	if started != nil {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	if delay != 0 {
		time.Sleep(delay)
	}
	monitor.mutex.Lock()
	defer monitor.mutex.Unlock()
	monitor.state.grabbed = true
	monitor.publish()
	if failApplied {
		return dbus.NewError("org.freedesktop.DBus.Error.Timeout", []any{"grab applied but timed out"})
	}
	return nil
}
func (monitor *FakeKeyboardMonitor) UngrabKeyboard() *dbus.Error {
	monitor.mutex.Lock()
	defer monitor.mutex.Unlock()
	monitor.ungrabCalls++
	monitor.state.grabbed = false
	monitor.publish()
	return nil
}
func (monitor *FakeKeyboardMonitor) SetKeyGrabs(modifiers []uint32, grabs []keyGrab) *dbus.Error {
	monitor.mutex.Lock()
	defer monitor.mutex.Unlock()
	monitor.setKeyGrabCalls++
	if monitor.rejectNext {
		monitor.rejectNext = false
		return dbus.NewError("org.freedesktop.DBus.Error.Failed", []any{"grab update denied"})
	}
	monitor.state.modifiers, monitor.state.grabs = modifiers, grabs
	monitor.publish()
	return nil
}

func (monitor *FakeKeyboardMonitor) grab_state() (grabbed bool, grabCalls, ungrabCalls, keyGrabs int) {
	monitor.mutex.Lock()
	defer monitor.mutex.Unlock()
	return monitor.state.grabbed, monitor.grabCalls, monitor.ungrabCalls, len(monitor.state.grabs)
}

func (monitor *FakeKeyboardMonitor) fail_next_grab() {
	monitor.mutex.Lock()
	defer monitor.mutex.Unlock()
	monitor.failGrabNext = true
}

func (monitor *FakeKeyboardMonitor) delay_next_grab(delay time.Duration) <-chan struct{} {
	started := make(chan struct{}, 1)
	monitor.mutex.Lock()
	defer monitor.mutex.Unlock()
	monitor.grabDelay, monitor.grabStarted = delay, started
	return started
}

func wait_for(t *testing.T, check func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatal(message)
		}
		time.Sleep(time.Millisecond)
	}
}

func start_monitor(t *testing.T) *FakeKeyboardMonitor {
	t.Helper()
	if os.Getenv("CTHULHU_NATIVE_DBUS_TEST") != "1" {
		t.Skip("requires CTHULHU_NATIVE_DBUS_TEST=1 and a private dbus-run-session")
	}
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		t.Fatal("missing private session bus")
	}
	connection, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	monitor := &FakeKeyboardMonitor{connection: connection, changes: make(chan MonitorSnapshot, 128)}
	if err := connection.Export(monitor, managerPath, monitorInterface); err != nil {
		t.Fatal(err)
	}
	if result, err := connection.RequestName(managerName, dbus.NameFlagDoNotQueue); err != nil || result != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("manager name: %v %v", result, err)
	}
	return monitor
}

func start_keyboard(t *testing.T, monitor *FakeKeyboardMonitor) *Keyboard {
	t.Helper()
	keyboard := New([]string{"Insert", "KP_Insert"}, input.DesktopKeyboardLayout, nil)
	if err := keyboard.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := keyboard.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return len(state.modifiers) == 3 })
	return keyboard
}

func wait_snapshot(t *testing.T, monitor *FakeKeyboardMonitor, check func(MonitorSnapshot) bool) MonitorSnapshot {
	t.Helper()
	for {
		select {
		case state := <-monitor.changes:
			if check(state) {
				return state
			}
		case <-time.After(3 * time.Second):
			t.Fatal("keyboard protocol update timed out")
		}
	}
}

func emit_key(t *testing.T, connection *dbus.Conn, client string, symbol uint32, code uint16, state uint32, released bool) {
	t.Helper()
	message := &dbus.Message{Type: dbus.TypeSignal, Headers: map[dbus.HeaderField]dbus.Variant{
		dbus.FieldDestination: dbus.MakeVariant(client), dbus.FieldPath: dbus.MakeVariant(managerPath),
		dbus.FieldInterface: dbus.MakeVariant(monitorInterface), dbus.FieldMember: dbus.MakeVariant("KeyEvent"),
		dbus.FieldSignature: dbus.MakeVariant(dbus.SignatureOf(released, state, symbol, uint32(0), code)),
	}, Body: []any{released, state, symbol, uint32(0), code}}
	if call := connection.Send(message, make(chan *dbus.Call, 1)); call.Err != nil {
		t.Fatal(call.Err)
	}
}

func (monitor *FakeKeyboardMonitor) key(t *testing.T, symbol uint32, code uint16, state uint32, released bool) {
	monitor.mutex.Lock()
	client := monitor.state.client
	monitor.mutex.Unlock()
	emit_key(t, monitor.connection, client, symbol, code, state, released)
}

func await_command(t *testing.T, keyboard *Keyboard, command input.Command) input.CommandEvent {
	t.Helper()
	select {
	case event := <-keyboard.commands:
		if event.Command != command {
			t.Fatalf("command = %q, want %q", event.Command, command)
		}
		return event
	case <-time.After(3 * time.Second):
		t.Fatalf("command %q timed out", command)
	}
	return input.CommandEvent{}
}

func await_input(t *testing.T, keyboard *Keyboard, name string) input.Event {
	t.Helper()
	select {
	case event := <-keyboard.events:
		if event.Name != name {
			t.Fatalf("input = %q, want %q", event.Name, name)
		}
		return event
	case <-time.After(3 * time.Second):
		t.Fatalf("input %q timed out", name)
	}
	return input.Event{}
}

func TestNativeKeyboardProtocolCommandsMonitoringAndCleanup(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := start_keyboard(t, monitor)
	monitor.key(t, 'x', 53, 0, false)
	monitor.key(t, 'x', 53, 0, true)
	press := await_input(t, keyboard, "x")
	release := await_input(t, keyboard, "x")
	if !press.Pressed || release.Pressed || release.Timestamp <= press.Timestamp {
		t.Fatal("input transition order lost")
	}
	for _, modifierFirst := range []bool{false, true} {
		monitor.key(t, 0xff63, 118, 0, false)
		monitor.key(t, 's', 39, 0, false)
		monitor.key(t, 's', 39, 0, false)
		await_command(t, keyboard, input.CycleSpeechMode)
		if modifierFirst {
			monitor.key(t, 0xff63, 118, 0, true)
		}
		monitor.key(t, 's', 39, 0, true)
		if !modifierFirst {
			monitor.key(t, 0xff63, 118, 0, true)
		}
		monitor.key(t, 'x', 53, 0, false)
		monitor.key(t, 'x', 53, 0, true)
		await_input(t, keyboard, "x")
		await_input(t, keyboard, "x")
		if len(keyboard.commands) != 0 || keyboard.CommandGrabActive() {
			t.Fatal("repeat command or sticky reader modifier")
		}
	}
	monitor.mutex.Lock()
	client := monitor.state.client
	monitor.mutex.Unlock()
	if err := keyboard.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	var exists bool
	if err := monitor.connection.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, client).Store(&exists); err != nil || exists {
		t.Fatalf("keyboard connection retained after Stop: %v %v", exists, err)
	}
}

func TestNativeKeyboardBrowseSecureAndLearnTransitions(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := start_keyboard(t, monitor)
	keyboard.SetBrowseNavigation(true)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool {
		for _, grab := range state.grabs {
			if grab.Symbol == 'h' {
				return true
			}
		}
		return false
	})
	monitor.key(t, 'h', 43, 0, false)
	monitor.key(t, 'h', 43, 0, true)
	await_command(t, keyboard, input.DocumentNextHeading)
	if loadShiftPairs().unshifted['#'] == '3' {
		monitor.key(t, '#', 12, 1, false)
		monitor.key(t, '3', 12, 0, true)
		await_command(t, keyboard, input.DocumentPreviousHeadingAtLevel3)
	}
	keyboard.SetNativeButtonFocus(true)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool {
		for _, grab := range state.grabs {
			if grab.Symbol == 0xff0d {
				return false
			}
		}
		return true
	})
	keyboard.SetSecureInputActive(true)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool {
		return !state.watching && len(state.modifiers) == 0 && len(state.grabs) == 0
	})
	keyboard.SetSecureInputActive(false)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return state.watching && len(state.modifiers) == 3 })
	monitor.key(t, 0xff63, 118, 0, false)
	monitor.key(t, 'h', 43, 0, false)
	if !await_command(t, keyboard, input.ToggleLearnMode).LearnModeStarted {
		t.Fatal("learn did not begin")
	}
	monitor.key(t, 'h', 43, 0, true)
	monitor.key(t, 0xff63, 118, 0, true)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return state.grabbed })
	monitor.key(t, 'q', 24, 0, false)
	monitor.key(t, 'q', 24, 0, true)
	await_command(t, keyboard, input.LearnKey)
	monitor.key(t, 0xff1b, 9, 0, false)
	monitor.key(t, 0xff1b, 9, 0, true)
	if await_command(t, keyboard, input.ToggleLearnMode).LearnModeStarted {
		t.Fatal("Escape entered learn mode")
	}
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return !state.grabbed })
	keyboard.SetCommandGrabs(false)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool {
		return len(state.modifiers) == 0 && len(state.grabs) == 0 && !state.grabbed
	})
	monitor.key(t, 'q', 24, 0, false)
	monitor.key(t, 'q', 24, 0, true)
	await_input(t, keyboard, "q")
	await_input(t, keyboard, "q")
}

func TestNativeKeyboardBindingUpdateRollbackAndHeldCancellation(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := start_keyboard(t, monitor)
	monitor.key(t, 0xff63, 118, 0, false)
	monitor.key(t, 's', 39, 0, false)
	await_command(t, keyboard, input.CycleSpeechMode)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := keyboard.SetKeyboardConfiguration(ctx, input.LaptopKeyboardLayout, []string{"Caps_Lock"}, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("held update = %v", err)
	}
	monitor.key(t, 's', 39, 0, true)
	monitor.key(t, 0xff63, 118, 0, true)
	monitor.mutex.Lock()
	monitor.rejectNext = true
	monitor.mutex.Unlock()
	if err := keyboard.SetKeyboardConfiguration(context.Background(), input.LaptopKeyboardLayout, []string{"Caps_Lock"}, nil); err == nil {
		t.Fatal("rejected update accepted")
	}
	monitor.key(t, 0xff63, 118, 0, false)
	monitor.key(t, ' ', 65, 0, false)
	await_command(t, keyboard, input.Preferences)
	monitor.key(t, ' ', 65, 0, true)
	monitor.key(t, 0xff63, 118, 0, true)
	bindings := []input.BindingOverride{{Layout: input.LaptopKeyboardLayout, Scope: "global", Command: input.Preferences, Keys: []string{"Cthulhu+p"}}}
	if err := keyboard.SetKeyboardConfiguration(context.Background(), input.LaptopKeyboardLayout, []string{"Caps_Lock"}, bindings); err != nil {
		t.Fatal(err)
	}
	monitor.key(t, 0xffe5, 66, 0, false)
	monitor.key(t, 'p', 33, 0, false)
	await_command(t, keyboard, input.Preferences)
	monitor.key(t, 'p', 33, 0, true)
	monitor.key(t, 0xffe5, 66, 0, true)
}

func TestNativeKeyboardRejectsSpoofedSignalsAndServiceLoss(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := start_keyboard(t, monitor)
	impostor, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer impostor.Close()
	monitor.mutex.Lock()
	client := monitor.state.client
	monitor.mutex.Unlock()
	emit_key(t, impostor, client, 0xff63, 118, 0, false)
	if err := impostor.BusObject().Call("org.freedesktop.DBus.GetId", 0).Err; err != nil {
		t.Fatal(err)
	}
	monitor.key(t, 's', 39, 0, false)
	monitor.key(t, 's', 39, 0, true)
	await_input(t, keyboard, "s")
	await_input(t, keyboard, "s")
	if len(keyboard.commands) != 0 {
		t.Fatal("untrusted signal created reader modifier")
	}
	monitor.connection.ReleaseName(managerName)
	select {
	case <-keyboard.failures:
	case <-time.After(3 * time.Second):
		t.Fatal("service loss not detected")
	}
	select {
	case <-keyboard.done:
	case <-time.After(3 * time.Second):
		t.Fatal("service loss did not close keyboard connection")
	}
}

func TestNativeKeyboardDeniedWatchCleansUp(t *testing.T) {
	monitor := start_monitor(t)
	monitor.mutex.Lock()
	monitor.rejectWatch = true
	monitor.mutex.Unlock()
	keyboard := New([]string{"Insert"}, input.DesktopKeyboardLayout, nil)
	if err := keyboard.Start(context.Background()); err == nil {
		t.Fatal("denied watch accepted")
	}
	if err := keyboard.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	var exists bool
	if err := monitor.connection.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.stormux.Cthulhu.KeyboardMonitor").Store(&exists); err != nil || exists {
		t.Fatal("partial startup retained keyboard identity")
	}
}

func TestNativeKeyboardRapidSecureCycleRetiresHeldModifier(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := start_keyboard(t, monitor)
	monitor.key(t, 0xff63, 118, 0, false)
	monitor.key(t, 't', 28, 0, false)
	await_command(t, keyboard, input.PresentTime)
	keyboard.SetSecureInputActive(true)
	keyboard.SetSecureInputActive(false)
	// The old physical releases may have been discarded while secure. Plain Q
	// must reach monitoring rather than becoming a stale Cthulhu+Q command.
	monitor.key(t, 'q', 24, 0, false)
	monitor.key(t, 'q', 24, 0, true)
	await_input(t, keyboard, "q")
	await_input(t, keyboard, "q")
	if len(keyboard.commands) != 0 || keyboard.CommandGrabActive() {
		t.Fatal("secure cycle retained reader chord")
	}
}

func TestNativeKeyboardStartsSecureWithoutMonitoringOrGrabs(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := New([]string{"Insert"}, input.DesktopKeyboardLayout, nil)
	keyboard.SetSecureInputActive(true)
	if err := keyboard.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer keyboard.Stop(context.Background())
	state := wait_snapshot(t, monitor, func(MonitorSnapshot) bool { return true })
	if state.watching || state.grabbed || len(state.modifiers) != 0 || len(state.grabs) != 0 {
		t.Fatal("secure startup acquired keyboard access")
	}
	keyboard.SetSecureInputActive(false)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return state.watching && len(state.modifiers) == 1 })
}

func TestNativeBypassAndInternalUIGrabLifecycle(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := start_keyboard(t, monitor)
	keyboard.SetBrowseNavigation(true)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return len(state.grabs) != 0 })
	monitor.key(t, 'h', 43, 0, false)
	await_command(t, keyboard, input.DocumentNextHeading)
	keyboard.SetCommandBypass(true)
	heldDeadline := time.Now().Add(75 * time.Millisecond)
	for time.Now().Before(heldDeadline) {
		if _, _, _, keyGrabs := monitor.grab_state(); keyGrabs == 0 {
			t.Fatal("bypass was applied while a key was held")
		}
		time.Sleep(time.Millisecond)
	}
	monitor.key(t, 'h', 43, 0, true)
	keyboard.SetCommandBypass(true)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return len(state.grabs) == 0 })
	deadline := time.Now().Add(3 * time.Second)
	for !keyboard.CommandBypassEnabled() {
		if time.Now().After(deadline) {
			t.Fatal("bypass was not applied")
		}
		time.Sleep(time.Millisecond)
	}
	// The retained toggle chord still dispatches through the modifier watch.
	monitor.key(t, 0xff63, 118, 0, false)
	monitor.key(t, 'z', 52, 0, false)
	await_command(t, keyboard, input.ToggleCommandBypass)
	monitor.key(t, 'z', 52, 0, true)
	monitor.key(t, 0xff63, 118, 0, true)
	keyboard.SetCommandBypass(false)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return len(state.grabs) != 0 })

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	session, err := keyboard.BeginInternalUI(ctx)
	if err != nil || session == 0 {
		t.Fatalf("begin internal UI: session %d, %v", session, err)
	}
	if !keyboard.InternalUIActive() || keyboard.InternalUISession() != session {
		t.Fatal("internal UI session not published")
	}
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return state.grabbed })
	monitor.key(t, 'a', 38, 0, false)
	event := await_command(t, keyboard, input.InternalUIKey)
	if event.UISession != session || event.Text != "a" {
		t.Fatalf("internal UI key = %+v", event)
	}
	monitor.key(t, 'a', 38, 0, true)
	if err := keyboard.EndInternalUI(ctx, session); err != nil {
		t.Fatal(err)
	}
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return !state.grabbed })
	if keyboard.InternalUIActive() || keyboard.InternalUISession() != 0 {
		t.Fatal("internal UI session survived end")
	}
}

func TestNativeInternalUISecureTransitionRevokesSession(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := start_keyboard(t, monitor)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	session, err := keyboard.BeginInternalUI(ctx)
	if err != nil || session == 0 {
		t.Fatalf("begin internal UI: session %d, %v", session, err)
	}
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return state.grabbed })

	keyboard.SetSecureInputActive(true)
	if event := await_command(t, keyboard, input.InternalUIDismiss); event.UISession != session {
		t.Fatalf("secure dismiss session = %d, want %d", event.UISession, session)
	}
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return !state.watching && !state.grabbed })
	if keyboard.InternalUIActive() || keyboard.InternalUISession() != 0 {
		t.Fatal("internal UI session survived secure transition")
	}
	_, grabCalls, _, _ := monitor.grab_state()
	if _, err := keyboard.BeginInternalUI(ctx); err == nil {
		t.Fatal("internal UI began while secure")
	}
	if _, afterCalls, _, _ := monitor.grab_state(); afterCalls != grabCalls {
		t.Fatal("rejected secure begin still grabbed the keyboard")
	}

	keyboard.SetSecureInputActive(false)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return state.watching && !state.grabbed })
	session, err = keyboard.BeginInternalUI(ctx)
	if err != nil || session == 0 {
		t.Fatalf("begin internal UI after unlock: session %d, %v", session, err)
	}
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return state.grabbed })
	monitor.key(t, 0xff1b, 9, 0, false)
	event := await_command(t, keyboard, input.InternalUIKey)
	if event.UISession != session || event.Chord.Symbol != 0xff1b {
		t.Fatalf("internal UI Escape = %+v", event)
	}
	monitor.key(t, 0xff1b, 9, 0, true)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return !state.grabbed })
	if err := keyboard.EndInternalUI(ctx, session); err != nil {
		t.Fatal(err)
	}
}

func TestNativeInternalUIEndWaitsForHeldKeyRelease(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := start_keyboard(t, monitor)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	session, err := keyboard.BeginInternalUI(ctx)
	if err != nil || session == 0 {
		t.Fatalf("begin internal UI: session %d, %v", session, err)
	}
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return state.grabbed })
	monitor.key(t, 0xff0d, 36, 0, false)
	await_command(t, keyboard, input.InternalUIKey)

	closed := make(chan error, 1)
	go func() { closed <- keyboard.EndInternalUI(ctx, session) }()
	wait_for(t, func() bool { return !keyboard.InternalUIActive() }, "session identity was not revoked promptly")
	if grabbed, _, _, _ := monitor.grab_state(); !grabbed {
		t.Fatal("keyboard was ungrabbed while Enter was held")
	}
	if !keyboard.InternalUIEchoActive() {
		t.Fatal("UI echo suppression ended before held key release")
	}
	select {
	case err := <-closed:
		t.Fatalf("EndInternalUI returned before held key release: %v", err)
	default:
	}
	monitor.key(t, 0xff0d, 36, 0, true)
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("EndInternalUI did not return after key release")
	}
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return !state.grabbed })
	if keyboard.InternalUIEchoActive() {
		t.Fatal("UI echo suppression survived ungrab")
	}
}

func TestNativeInternalUIRepeatsKeys(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := start_keyboard(t, monitor)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	session, err := keyboard.BeginInternalUI(ctx)
	if err != nil {
		t.Fatal(err)
	}
	monitor.key(t, 0xff08, 22, 0, false)
	monitor.key(t, 0xff08, 22, 0, false)
	for i := 0; i < 2; i++ {
		if event := await_command(t, keyboard, input.InternalUIKey); event.UISession != session || event.Chord.Symbol != 0xff08 {
			t.Fatalf("Backspace repeat %d = %+v", i, event)
		}
	}
	monitor.key(t, 0xff08, 22, 0, true)
	if err := keyboard.EndInternalUI(ctx, session); err != nil {
		t.Fatal(err)
	}
}

func TestNativeInternalUISuspensionDismissesBeforeHeldRelease(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := start_keyboard(t, monitor)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	session, err := keyboard.BeginInternalUI(ctx)
	if err != nil {
		t.Fatal(err)
	}
	monitor.key(t, 0xff0d, 36, 0, false)
	await_command(t, keyboard, input.InternalUIKey)
	keyboard.SetCommandGrabs(false)
	if event := await_command(t, keyboard, input.InternalUIDismiss); event.UISession != session {
		t.Fatalf("suspension dismiss = %+v", event)
	}
	if keyboard.InternalUIActive() {
		t.Fatal("internal UI stayed active after command grabs were suspended")
	}
	if grabbed, _, _, _ := monitor.grab_state(); !grabbed {
		t.Fatal("keyboard ungrabbed while Enter was held")
	}
	monitor.key(t, 'a', 38, 0, false)
	monitor.key(t, 'a', 38, 0, true)
	monitor.key(t, 0xff0d, 36, 0, true)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return !state.grabbed && len(state.grabs) == 0 })
	if len(keyboard.commands) != 0 || len(keyboard.events) != 0 {
		t.Fatal("keys from the closing UI reached command routing or monitoring")
	}
	if err := keyboard.EndInternalUI(ctx, session); err != nil {
		t.Fatal(err)
	}
}

func TestNativeShowActionsCapturePreservesHeldReaderModifier(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := start_keyboard(t, monitor)
	monitor.key(t, 0xff63, 118, 0, false)
	monitor.key(t, 0xffe1, 50, 1, false)
	monitor.key(t, 'A', 38, 1, false)
	opened := await_command(t, keyboard, input.ShowActions)
	if opened.UISession == 0 || opened.UISession != keyboard.InternalUISession() {
		t.Fatalf("ShowActions did not capture atomically: %+v", opened)
	}
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return state.grabbed })
	// Insert is still held from the opening chord. Its router state must
	// survive the synchronous capture so this cannot become field text.
	monitor.key(t, 'x', 53, 1, false)
	monitor.key(t, 'x', 53, 1, true)
	monitor.key(t, 'A', 38, 1, true)
	monitor.key(t, 0xffe1, 50, 0, true)
	monitor.key(t, 0xff63, 118, 0, true)
	monitor.key(t, 'a', 38, 0, false)
	event := await_command(t, keyboard, input.InternalUIKey)
	if event.UISession != opened.UISession || event.Text != "a" {
		t.Fatalf("first internal UI key = %+v", event)
	}
	monitor.key(t, 'a', 38, 0, true)
	monitor.key(t, 0xff1b, 9, 0, false)
	await_command(t, keyboard, input.InternalUIKey)
	monitor.key(t, 0xff1b, 9, 0, true)
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return !state.grabbed })
}

func TestNativeShowActionsSecureTransitionDoesNotBlockLock(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := start_keyboard(t, monitor)
	started := monitor.delay_next_grab(300 * time.Millisecond)
	monitor.key(t, 0xff63, 118, 0, false)
	monitor.key(t, 0xffe1, 50, 1, false)
	monitor.key(t, 'A', 38, 1, false)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("GrabKeyboard was not started")
	}
	secureDone := make(chan struct{})
	go func() {
		keyboard.SetSecureInputActive(true)
		close(secureDone)
	}()
	select {
	case <-secureDone:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("secure transition blocked behind ShowActions capture")
	}
	if event := await_command(t, keyboard, input.InternalUIDismiss); event.UISession == 0 {
		t.Fatalf("secure dismiss event = %+v", event)
	}
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return !state.watching && !state.grabbed })
	keyboard.SetSecureInputActive(false)
	deadline := time.Now().Add(3 * time.Second)
	for {
		monitor.mutex.Lock()
		state := monitor.state
		setKeyGrabCalls, snapshotQueue := monitor.setKeyGrabCalls, len(monitor.changes)
		monitor.mutex.Unlock()
		if state.watching && !state.grabbed {
			break
		}
		if time.Now().After(deadline) {
			select {
			case err := <-keyboard.Failures():
				t.Fatalf("keyboard did not resume watching after unlock: watching=%v grabbed=%v secure=%v enabled=%v uiSession=%d setKeyGrabCalls=%d snapshotQueue=%d failure=%v", state.watching, state.grabbed, keyboard.secure.Load(), keyboard.enabled.Load(), keyboard.InternalUISession(), setKeyGrabCalls, snapshotQueue, err)
			default:
				t.Fatalf("keyboard did not resume watching after unlock: watching=%v grabbed=%v secure=%v enabled=%v uiSession=%d setKeyGrabCalls=%d snapshotQueue=%d", state.watching, state.grabbed, keyboard.secure.Load(), keyboard.enabled.Load(), keyboard.InternalUISession(), setKeyGrabCalls, snapshotQueue)
			}
		}
		time.Sleep(time.Millisecond)
	}
}

func TestNativeInternalUIRecoversAmbiguousGrabFailure(t *testing.T) {
	monitor := start_monitor(t)
	keyboard := start_keyboard(t, monitor)
	monitor.fail_next_grab()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if session, err := keyboard.BeginInternalUI(ctx); err == nil || session != 0 {
		t.Fatalf("ambiguous grab begin = session %d, %v", session, err)
	}
	wait_for(t, func() bool {
		grabbed, _, ungrabCalls, _ := monitor.grab_state()
		return !grabbed && ungrabCalls != 0
	}, "ambiguous grab was not reconciled with UngrabKeyboard")
	session, err := keyboard.BeginInternalUI(ctx)
	if err != nil || session == 0 {
		t.Fatalf("begin after grab recovery: session %d, %v", session, err)
	}
	wait_snapshot(t, monitor, func(state MonitorSnapshot) bool { return state.grabbed })
	if err := keyboard.EndInternalUI(ctx, session); err != nil {
		t.Fatal(err)
	}
}
