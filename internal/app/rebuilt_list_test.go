// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/input"
)

type keyCounter struct{ presses atomic.Uint64 }

func (keys *keyCounter) RecentInput() input.Activity {
	return input.Activity{InputSequence: keys.presses.Load()}
}

// A rebuilt list replaces its focused row. The old row can die before or
// after the list selects the new one; both must read the same.
func TestRebuiltListKeepsFocus(t *testing.T) {
	const list, other = "/window/timelines", "/window/posts"
	row := func(table string, number int, name string, focused bool) atspi.Snapshot {
		snapshot := atspi.NewSnapshot(fmt.Sprint(table, "/", number), name, "table cell", "", "")
		snapshot.BusName, snapshot.GUITable, snapshot.TablePath = ":1.2", true, table
		snapshot.StatesKnown, snapshot.Focused, snapshot.Selected = true, focused, true
		return snapshot
	}
	type rebuild struct {
		table   string
		name    string
		focused bool
		key     bool
	}
	for _, test := range []struct {
		name     string
		first    string
		rebuilds []rebuild
		want     []string
	}{
		{"arrowing", "Home", []rebuild{{list, "Notifications", true, true}, {list, "Home", true, true}}, []string{"Notifications", "Home"}},
		{"same words after a key", "Home", []rebuild{{list, "Home", true, true}}, []string{"Home"}},
		{"refresh", "A post, 7 minutes ago", []rebuild{{list, "A post, 8 minutes ago", true, false}, {list, "A post, 1 hour ago", true, false}}, nil},
		{"refresh, then arrowing", "A post, just now", []rebuild{{list, "A post, 5 seconds ago", true, false}, {list, "Next post", true, true}}, []string{"Next post"}},
		{"another row without a key", "Track 1", []rebuild{{list, "Track 2", true, false}}, []string{"Track 2"}},
		{"list without focus", "Home", []rebuild{{other, "A post", false, true}}, nil},
		{"another list", "Home", []rebuild{{other, "A post", true, true}}, nil},
	} {
		for _, diesFirst := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, dies first %v", test.name, diesFirst), func(t *testing.T) {
				speech := &fakeSpeechQueue{spoken: make(chan string, 16)}
				adapter := &fakeAdapter{events: make(chan atspi.Event, 16)}
				keys := &keyCounter{}
				keys.presses.Store(1)
				ctx, cancel := context.WithCancel(context.Background())
				done := make(chan struct{})
				go func() {
					_ = processEventsWithInput(ctx, slog.New(slog.DiscardHandler), speech, adapter, nil, nil, 0, nil, keys, nil, nil)
					close(done)
				}()
				defer func() { cancel(); <-done }()
				window := atspi.NewObjectID(":1.2", "/window")
				send := func(event atspi.Event) {
					event.Window = window
					adapter.events <- event
				}
				hear := func() string {
					select {
					case text := <-speech.spoken:
						return text
					case <-time.After(2 * time.Second):
						t.Fatal("timed out waiting for speech")
						return ""
					}
				}
				// A named button marks the end of everything sent before it.
				flush := func(number int) (heard []string) {
					marker := atspi.NewSnapshot(fmt.Sprint("/window/marker", number), "Marker", "push button", "", "")
					marker.BusName = ":1.2"
					send(atspi.NewEvent(atspi.FocusEvent, marker))
					for {
						text := hear()
						if text == "Marker, push button" {
							return heard
						}
						heard = append(heard, text)
					}
				}

				current := row(list, 0, test.first, true)
				send(atspi.NewEvent(atspi.FocusEvent, current))
				hear()
				var heard []string
				for index, next := range test.rebuilds {
					if next.key {
						keys.presses.Add(1)
					}
					replacement := row(next.table, index+1, next.name, next.focused)
					defunct := atspi.NewEvent(atspi.DefunctStateEvent, current)
					defunct.Detail1 = 1
					selected := atspi.NewManagedDescendantEvent(atspi.SelectionChangedEvent, next.table, replacement)
					if diesFirst {
						send(defunct)
						send(selected)
					} else {
						send(selected)
						send(defunct)
					}
					current = replacement
					// The key must belong to this rebuild only, so wait until
					// the loop has taken both events before the next one.
					for deadline := time.Now().Add(2 * time.Second); len(adapter.events) != 0 && time.Now().Before(deadline); {
						time.Sleep(time.Millisecond)
					}
					time.Sleep(5 * time.Millisecond)
				}
				heard = flush(0)
				if !slices.Equal(heard, test.want) {
					t.Fatalf("heard %q, want %q", heard, test.want)
				}
			})
		}
	}
}
