// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import (
	"fmt"
	"slices"
	"testing"
)

func TestChatTranscriptStoreIsBoundedAndForgets(t *testing.T) {
	var store chatTranscriptStore
	id := func(index int) ObjectID { return NewObjectID(":1.42", fmt.Sprintf("/transcript/%d", index)) }
	for index := range maxChatTranscripts + 1 {
		store.add(id(index))
		store.add(id(index))
	}
	if len(store) != maxChatTranscripts || slices.Contains(store, id(0)) || !slices.Contains(store, id(maxChatTranscripts)) {
		t.Fatalf("store keeps %d transcripts, first %v", len(store), store[0])
	}
	store.forget(id(1))
	if len(store) != maxChatTranscripts-1 || slices.Contains(store, id(1)) {
		t.Fatal("retired transcript is still known")
	}
}
