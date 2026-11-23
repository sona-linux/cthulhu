// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package tentacle

import (
	"context"
	"encoding/json"
	sdk "git.stormux.org/storm/cthulhu/sdk/go/tentacle"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestApplicationSDKPeer(t *testing.T) {
	mode := os.Getenv("CTHULHU_PRIVATE_APPLICATION_PEER")
	if mode == "" {
		return
	}
	automatic := mode != "scope"
	command := sdk.Command{ID: "probe", Title: "Application probe", Application: "Example App", Automation: automatic, Presentation: automatic, Interaction: automatic,
		Handle: func(context.Context, json.RawMessage) (any, error) {
			if !automatic {
				return "scoped", nil
			}
			return sdk.Interaction{Automation: &sdk.Automation{Actions: []sdk.AutomationAction{{Kind: "move", X: 5000, Y: 5000}}}, Done: true}, nil
		}}
	client := sdk.NewSessionClient()
	if err := sdk.ServeSession(os.Stdin, os.Stdout, []sdk.Command{command}, nil, client); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestApplicationSDKHostConformance(t *testing.T) {
	for _, language := range []string{"go", "python"} {
		for _, mode := range []string{"scope", "automation", "denied"} {
			t.Run(language+"/"+mode, func(t *testing.T) {
				t.Setenv("CTHULHU_PRIVATE_APPLICATION_PEER", mode)
				executable, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				program := []string{executable, "-test.run=^TestApplicationSDKPeer$"}
				if language == "python" {
					python, err := exec.LookPath("python3")
					if err != nil {
						t.Skip(err)
					}
					source, err := filepath.Abs("testdata/sdk_application_peer.py")
					if err != nil {
						t.Fatal(err)
					}
					program = []string{python, "-B", source}
				}
				manager := testManager(t, DefaultLimits(), nil)
				spec := Spec{ID: "probe", Program: program, SessionEvents: true, ApplicationBindings: true}
				if mode != "scope" {
					spec.Presentation = true
					spec.Interaction = true
					spec.Automation = mode == "automation"
				}
				session, err := manager.Start(t.Context(), spec)
				if err != nil {
					t.Fatal(err)
				}
				waitSignal(t, session.Ready())
				state, failure := session.Status()
				if mode == "denied" {
					if state != Failed {
						t.Fatalf("ungranted extension became %s", state)
					}
					return
				}
				if state != Ready || failure != nil {
					t.Fatalf("%s: %v", state, failure)
				}
				if err := session.Activate(); err != nil {
					t.Fatal(err)
				}
				pending, err := session.Invoke(t.Context(), "probe", nil)
				if err != nil {
					t.Fatal(err)
				}
				result := waitResult(t, pending)
				if result.Err != nil {
					t.Fatal(result.Err)
				}
				if mode == "scope" {
					if string(result.Value) != `"scoped"` {
						t.Fatal(string(result.Value))
					}
					return
				}
				var value sdk.Interaction
				if err := json.Unmarshal(result.Value, &value); err != nil {
					t.Fatal(err)
				}
				if value.Automation == nil || len(value.Automation.Actions) != 1 {
					t.Fatal(string(result.Value))
				}
			})
		}
	}
}
