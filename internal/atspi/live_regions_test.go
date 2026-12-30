// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"fmt"
	"testing"
)

func TestDeferredLiveRegionLifetime(t *testing.T) {
	var store deferredLiveRegionStore
	for index := range 40 {
		store.remember(testID(fmt.Sprintf("/region/%d", index)), testID("/document"))
	}
	if len(store) != 32 {
		t.Fatalf("unbounded deferred state: %d", len(store))
	}
	if _, found := store.take(testID("/region/0")); found {
		t.Fatal("oldest entry not evicted")
	}
	store.remember(testID("/region/39"), testID("/document"))
	if len(store) != 32 {
		t.Fatal("duplicate added a second entry")
	}
	document, found := store.take(testID("/region/39"))
	if !found || document != testID("/document") {
		t.Fatal("lost deferred owner")
	}
	if _, found = store.take(testID("/region/39")); found {
		t.Fatal("completed update remained deferred")
	}
	store.remember(testID("/other_region"), testID("/other_document"))
	store.forgetDocument(testID("/document"))
	if len(store) != 1 || store[0].document != testID("/other_document") {
		t.Fatal("document retirement retained old entries or removed another document")
	}
}

func TestLiveOverridesFollowRegionAndDocument(t *testing.T) {
	var store liveOverrideStore
	document := testID("/document")
	region := func(index int) ObjectID { return testID(fmt.Sprintf("/region/%d", index)) }
	store.set(liveOverride{region(1), document, "off"})
	store.set(liveOverride{region(1), document, "polite"})
	if got, chosen := store.lookup(region(1)); !chosen || got != "polite" || len(store) != 1 {
		t.Fatalf("override = %q, %v, %v", got, chosen, store)
	}
	store.forget(document)
	if _, chosen := store.lookup(region(1)); chosen {
		t.Fatal("override survived its page")
	}
	for index := range 40 {
		store.set(liveOverride{region(index), document, "off"})
	}
	if _, oldest := store.lookup(region(0)); oldest || len(store) != 32 {
		t.Fatalf("store holds %d overrides", len(store))
	}
	store.forget(region(39))
	if _, chosen := store.lookup(region(39)); chosen {
		t.Fatal("override survived its region")
	}
	for from, want := range map[string]string{"off": "polite", "polite": "assertive", "assertive": "off"} {
		if got := nextLivePoliteness(from); got != want {
			t.Errorf("after %s = %s", from, got)
		}
	}
}
