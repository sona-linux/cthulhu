// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package atspi

import "slices"

const maxChatTranscripts = 64

// chatTranscriptStore remembers which objects supplied chat messages, oldest
// first, so that only their removal costs a check.
type chatTranscriptStore []ObjectID

func (store *chatTranscriptStore) add(transcript ObjectID) {
	if slices.Contains(*store, transcript) {
		return
	}
	if len(*store) == maxChatTranscripts {
		*store = slices.Delete(*store, 0, 1)
	}
	*store = append(*store, transcript)
}

func (store *chatTranscriptStore) forget(transcript ObjectID) {
	*store = slices.DeleteFunc(*store, func(known ObjectID) bool { return known == transcript })
}
