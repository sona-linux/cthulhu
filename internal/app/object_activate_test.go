// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later
package app

import (
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
)

func TestBehaviorDefaultActionPrefersActivationNames(t *testing.T) {
	for _, tc := range []struct {
		names []string
		want  string
		ok    bool
	}{
		{nil, "", false},
		{[]string{"showMenu", "click"}, "click", true},
		{[]string{"jump"}, "jump", true},
		{[]string{"Press", "showMenu"}, "Press", true},
		{[]string{"customThing"}, "customThing", true},
	} {
		actions := make([]atspi.AccessibleAction, len(tc.names))
		for i, name := range tc.names {
			actions[i] = atspi.AccessibleAction{Name: name}
		}
		got, ok := chooseDefaultAction(actions)
		if got != tc.want || ok != tc.ok {
			t.Errorf("actions %v: got %q %v, want %q %v", tc.names, got, ok, tc.want, tc.ok)
		}
	}
}
