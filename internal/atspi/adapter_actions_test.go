// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import "testing"

func TestActionTargetCurrentFor(t *testing.T) {
	id := func(path string) ObjectID { return ObjectID{BusName: ":1.1", Path: path} }
	chosen := ActionTarget{Object: id("/button"), Window: id("/window"), Focus: id("/button"), Epoch: 1, Role: "button"}
	reviewed := chosen
	reviewed.Focus = id("/entry")
	for name, test := range map[string]struct {
		chosen ActionTarget
		change func(*ActionTarget)
		want   bool
	}{
		"unchanged":              {chosen, func(*ActionTarget) {}, true},
		"window focused":         {chosen, func(target *ActionTarget) { target.Focus = target.Window }, true},
		"target focused":         {reviewed, func(target *ActionTarget) { target.Focus = target.Object }, true},
		"another control":        {chosen, func(target *ActionTarget) { target.Focus = id("/entry") }, false},
		"another window focused": {chosen, func(target *ActionTarget) { target.Focus = id("/dialog") }, false},
		"window changed":         {chosen, func(target *ActionTarget) { target.Window, target.Focus = id("/dialog"), id("/dialog") }, false},
		"foreground changed":     {chosen, func(target *ActionTarget) { target.Focus, target.Epoch = target.Window, 2 }, false},
		"role changed":           {chosen, func(target *ActionTarget) { target.Role = "link" }, false},
	} {
		current := test.chosen
		test.change(&current)
		if got := current.currentFor(test.chosen); got != test.want {
			t.Errorf("%s: got %v, want %v", name, got, test.want)
		}
	}
}
