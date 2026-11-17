// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package emoji

import (
	"strings"
	"testing"

	commonemoji "git.stormux.org/storm/screenreader-common/emoji"
	ui "git.stormux.org/storm/screenreader-common/internalui"
)

func TestCatalogUniquenessAndSequences(t *testing.T) {
	seen := map[string]bool{}
	strip := strings.NewReplacer("\ufe0e", "", "\ufe0f", "")
	for _, category := range commonemoji.Categories() {
		for _, item := range category.Entries {
			id := strip.Replace(item.ID)
			if seen[id] {
				t.Fatalf("duplicate presentation: %q", item.ID)
			}
			seen[id] = true
		}
	}
	if len(seen) != 506 || !seen["🧑‍🚀"] || !seen["🐐"] || !seen["🎉"] || !seen["💋"] {
		t.Fatalf("catalog missing entries: %d", len(seen))
	}
}

func TestKissMarkSearch(t *testing.T) {
	session, err := NewSession(false)
	if err != nil {
		t.Fatal(err)
	}
	session.Handle(ui.Key{Name: "tab"})
	session.Handle(ui.Key{Text: "Kiss mark"})
	if got := selected(session); got != "💋" {
		t.Fatalf("kiss mark selection = %q", got)
	}
}
func TestPickerSearchSelectionAndIndependentCategories(t *testing.T) {
	session, err := NewSession(true)
	if err != nil {
		t.Fatal(err)
	}
	if got := session.Open(); got != "Emoji Menu. All tab" {
		t.Fatal(got)
	}
	session.Handle(ui.Key{Name: "tab"})
	session.Handle(ui.Key{Text: "astronaut"})
	if got := selected(session); got != "🧑‍🚀" {
		t.Fatalf("sequence changed: %q", got)
	}
	// Empty results must not activate or retain a previous selection.
	session.Handle(ui.Key{Text: "zz"})
	if selected(session) != "" || session.Handle(ui.Key{Name: "enter"}).Action != "" {
		t.Fatal("stale selection after empty search")
	}
	session.Handle(ui.Key{Name: "backspace", Ctrl: true})
	session.Handle(ui.Key{Text: "goat"})
	if selected(session) != "🐐" {
		t.Fatal("search not reset")
	}
	// Forward and reverse Tab include the checkbox and category strip.
	session.Handle(ui.Key{Name: "tab"})
	session.Handle(ui.Key{Name: "space", Text: " "})
	SyncCopy(session)
	if copied(session) {
		t.Fatal("checkbox did not toggle")
	}
	session.Handle(ui.Key{Name: "tab"})
	session.Handle(ui.Key{Name: "right"})
	session.Handle(ui.Key{Name: "tab"})
	if strings.Contains(session.Presentation().Speech, "Goat") {
		t.Fatal("category search leaked")
	}
	session.Handle(ui.Key{Name: "tab", Shift: true})
	session.Handle(ui.Key{Name: "left"})
	session.Handle(ui.Key{Name: "tab"})
	if selected(session) != "🐐" {
		t.Fatal("category search not retained")
	}
	if got := session.Handle(ui.Key{Name: "enter"}).Action; got != "select-grid-item" {
		t.Fatal(got)
	}
	other, _ := NewSession(true)
	other.Handle(ui.Key{Name: "tab"})
	if selected(other) == "🐐" {
		t.Fatal("new picker inherited search")
	}
}

func selected(session *ui.Session) string {
	id, _, _ := Selection(session)
	return id
}

func copied(session *ui.Session) bool {
	checked, _ := CopyChecked(session)
	return checked
}

func TestCopyChoiceFollowsEveryTab(t *testing.T) {
	session, err := NewSession(false)
	if err != nil {
		t.Fatal(err)
	}
	session.Handle(ui.Key{Name: "tab"})
	session.Handle(ui.Key{Name: "tab"})
	session.Handle(ui.Key{Name: "space", Text: " "})
	SyncCopy(session)
	for key, control := range session.Values() {
		if control.Kind == ui.CheckBox && !control.Checked {
			t.Fatalf("%s kept the old copy choice", key)
		}
	}
	session.Close()
	if _, ok := CopyChecked(session); ok {
		t.Fatal("closed picker still reported a copy choice")
	}
}
