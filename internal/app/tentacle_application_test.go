// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"context"
	"os"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/ocr"
)

type windowOnlyApplication struct{}

func (windowOnlyApplication) ApplicationWindow(string) (uint64, error) { return 42, nil }
func TestApplicationOnlyCommandDoesNotRequireAutomation(t *testing.T) {
	runtime, bindings, marker := readerTentacleFixture(t, "called", false)
	if err := runtime.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	chord, _ := input.ParseCommandChord("F9")
	waitTentacle(t, func() bool { return runtime.Describe(chord, input.DesktopKeyboardLayout, false) != "" })
	command := bindings.TentacleBindings()[0].Command
	runtime.mutex.Lock()
	registered := runtime.commands[command]
	registered.application = "example"
	runtime.commands[command] = registered
	runtime.application = windowOnlyApplication{}
	runtime.mutex.Unlock()
	if !runtime.Invoke(context.Background(), command) {
		t.Fatal("application command not handled")
	}
	waitTentacle(t, func() bool { _, err := os.Stat(marker); return err == nil })
}

func TestOCRRetainsApplicationShortcutObservations(t *testing.T) {
	for _, matching := range []bool{false, true} {
		session, keys, _, engine, _ := ocrTestSession(t)
		session.tentacleBindings = func() []input.BindingOverride {
			return []input.BindingOverride{{Layout: input.DesktopKeyboardLayout, Scope: "global", Application: "ck3", Command: "tentacle/test/click", Keys: []string{"/"}}}
		}
		session.applicationWindow = func(string) (uint64, error) {
			if matching {
				return 42, nil
			}
			return 99, nil
		}
		session.Handle(input.CommandEvent{Command: input.OCRWindow, Timestamp: 100})
		ocrTestReceive(t, keys.calls)
		session.Input(input.Event{Name: "slash", Pressed: true, Timestamp: 101})
		session.mu.Lock()
		active := session.cancel != nil
		session.mu.Unlock()
		if active != matching {
			t.Fatalf("matching=%v active=%v", matching, active)
		}
		engine.results <- ocr.Result{}
	}
}

func TestOCRUnscopedTentacleKeepsLegacyRetirement(t *testing.T) {
	session, keys, _, engine, _ := ocrTestSession(t)
	session.tentacleBindings = func() []input.BindingOverride {
		return []input.BindingOverride{{Layout: input.DesktopKeyboardLayout, Scope: "global", Command: "tentacle/test/unscoped", Keys: []string{"/"}}}
	}
	session.Handle(input.CommandEvent{Command: input.OCRWindow, Timestamp: 100})
	ocrTestReceive(t, keys.calls)
	session.Input(input.Event{Name: "slash", Pressed: true, Timestamp: 101})
	session.mu.Lock()
	active := session.cancel != nil
	session.mu.Unlock()
	engine.results <- ocr.Result{}
	if active {
		t.Fatal("unscoped Tentacle changed legacy OCR retirement")
	}
}

func TestOCRDispatchRetiresCommandsOutsideCurrentApplication(t *testing.T) {
	for _, mode := range []string{"unscoped", "other-window", "other-layout", "reader"} {
		t.Run(mode, func(t *testing.T) {
			session, keys, _, engine, _ := ocrTestSession(t)
			binding := input.BindingOverride{Layout: input.DesktopKeyboardLayout, Scope: "global", Application: "ck3", Command: "tentacle/test/click", Keys: []string{"/"}}
			if mode == "unscoped" {
				binding.Application = ""
			}
			if mode == "other-layout" {
				binding.Layout = input.LaptopKeyboardLayout
			}
			session.tentacleBindings = func() []input.BindingOverride { return []input.BindingOverride{binding} }
			session.applicationWindow = func(string) (uint64, error) {
				if mode == "other-window" {
					return 99, nil
				}
				return 42, nil
			}
			command := binding.Command
			if mode == "reader" {
				command = input.PresentWindowTitle
			}
			session.Handle(input.CommandEvent{Command: input.OCRWindow, Timestamp: 100})
			ocrTestReceive(t, keys.calls)
			if session.Handle(input.CommandEvent{Command: command, Timestamp: 101}) {
				t.Fatal("OCR swallowed an ordinary command")
			}
			session.mu.Lock()
			active := session.cancel != nil
			session.mu.Unlock()
			engine.results <- ocr.Result{}
			if active {
				t.Fatal("command outside the current application retained OCR")
			}
		})
	}
}
