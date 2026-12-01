// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/webscripts"
)

// Records how the browser exposes the widgets behind three web mode and
// presentation rules: a native disclosure summary, a focusable splitter, and
// checkable tree items. The reader's rules depend on these exact traits.
func TestNativeBrowserWebWidgetTraits(t *testing.T) {
	if os.Getenv("CTHULHU_NATIVE_BROWSER") != "1" {
		t.Skip("requires private browser session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	adapter := New()
	if err := adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer adapter.Stop(context.Background())
	if _, err := adapter.CaptureDesktop(ctx); err != nil {
		t.Fatal(err)
	}
	// Native focus decides mode from the narrow ancestor-only context, not
	// the full document capture used by structural navigation.
	if out, err := exec.CommandContext(ctx, "xdotool", "key", "--clearmodifiers", "Tab").CombinedOutput(); err != nil {
		t.Fatalf("move focus: %v %s", err, out)
	}
	var focus ObjectID
	for !focus.Valid() {
		select {
		case event := <-adapter.Events():
			if (event.Type == FocusedStateEvent || event.Type == FocusEvent) && event.Detail1 == 1 && event.Source.Name == "Disclosure summary" {
				focus = event.Source.ID()
			}
		case <-ctx.Done():
			t.Fatal("focus event in the page missing")
		}
	}
	owner, err := adapter.CaptureDocumentContext(ctx, focus)
	if err != nil {
		t.Fatal(err)
	}
	if summary := owner.Ancestors[0]; summary.HTMLTag != "summary" || !summary.Focusable || !summary.Expandable {
		t.Fatalf("summary focus context: tag=%q focusable=%v expandable=%v", summary.HTMLTag, summary.Focusable, summary.Expandable)
	}
	document, err := adapter.CaptureDocument(ctx, focus)
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(name string) Snapshot {
		t.Helper()
		snapshot, err := document.Resolve(findNamedReference(t, document, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: role=%q tag=%q focusable=%v expandable=%v expanded=%v checkable=%v checked=%v xml-roles=%q",
			name, snapshot.Role, snapshot.HTMLTag, snapshot.Focusable, snapshot.Expandable, snapshot.Expanded,
			snapshot.Checkable, snapshot.Checked, snapshot.XMLRoles)
		return snapshot
	}
	if summary := resolve("Disclosure summary"); summary.HTMLTag != "summary" || summary.Role != "toggle button" || !summary.Focusable || !summary.Expandable {
		t.Errorf("summary traits: %+v", summary)
	}
	if splitter := resolve("Pane splitter"); splitter.Role != "separator" || !splitter.Focusable {
		t.Errorf("splitter traits: %+v", splitter)
	}
	if static := resolve("Static separator"); static.Role != "separator" || static.Focusable {
		t.Errorf("static separator traits: %+v", static)
	}
	if checked := resolve("Checked option"); checked.Role != "tree item" || !checked.Checkable || !checked.Checked {
		t.Errorf("checked tree item traits: %+v", checked)
	}
	if unchecked := resolve("Unchecked option"); !unchecked.Checkable || unchecked.Checked {
		t.Errorf("unchecked tree item traits: %+v", unchecked)
	}
	if plain := resolve("Plain option"); plain.Checkable {
		t.Errorf("plain tree item reported checkable: %+v", plain)
	}
	// The Steam naming fallback consumes an event snapshot. A full document
	// capture carrying IDs does not prove the event path carries them too.
	if out, err := exec.CommandContext(ctx, "xdotool", "key", "--clearmodifiers", "Tab", "Tab", "Tab").CombinedOutput(); err != nil {
		t.Fatalf("focus unnamed tab: %v %s", err, out)
	}
	for {
		select {
		case event := <-adapter.Events():
			if (event.Type != FocusedStateEvent && event.Type != FocusEvent) || !event.Source.Focused || event.Source.Role != "page tab" {
				continue
			}
			if event.Source.ElementID != "quickaccess_tab_3" || event.Source.Name != "" {
				t.Fatalf("unnamed tab event: id=%q name=%q", event.Source.ElementID, event.Source.Name)
			}
			name, ok := webscripts.SteamName("steamwebhelper", event.Source.Role, event.Source.Name, event.Source.ElementID)
			if !ok || name != "Friends" {
				t.Fatalf("Steam tab name from native event = %q, %v", name, ok)
			}
			if _, ok := webscripts.SteamName(event.Source.ApplicationProcess, event.Source.Role, event.Source.Name, event.Source.ElementID); ok {
				t.Fatal("ordinary browser received a Steam tab name")
			}
			return
		case <-ctx.Done():
			t.Fatal("unnamed tab focus event missing")
		}
	}
}
