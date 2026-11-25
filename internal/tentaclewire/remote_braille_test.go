// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package tentaclewire

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestRemoteBrailleDirections(t *testing.T) {
	size := RemoteBraille{Op: "size", Width: 40}
	route := RemoteBraille{Op: "gesture", Gesture: "route", Index: 3}
	cells := RemoteBraille{Op: "cells", Cells: []int{0, 255}}
	query := RemoteBraille{Op: "geometry"}
	answer := RemoteBraille{Op: "geometry", Width: 32}
	for _, test := range []struct {
		role    string
		request bool
		value   RemoteBraille
		want    bool
	}{
		{"controlled", true, size, true}, {"controlled", true, route, true}, {"controlled", true, cells, false},
		{"controlled", false, cells, true}, {"controlled", false, route, false},
		{"controller", true, cells, true}, {"controller", true, query, true}, {"controller", true, answer, false},
		{"controller", true, size, false}, {"controller", false, route, true}, {"controller", false, answer, true},
		{"controller", false, cells, false}, {"observer", true, size, false},
	} {
		if got := ValidRemoteBrailleFor(test.role, test.request, test.value); got != test.want {
			t.Fatalf("%s request=%t %+v = %t", test.role, test.request, test.value, got)
		}
	}
	for _, raw := range []string{
		`{"op":"cells","cells":[]}`, `{"op":"cells","cells":[-1]}`, `{"op":"size","width":4097}`,
		`{"op":"gesture","gesture":"route","index":4096}`, `{"op":"gesture","gesture":"script"}`,
		`{"op":"gesture","gesture":"pan-left","index":1}`, `{"width":3}`, `{"op":"size","width":3,"text":"x"}`,
	} {
		var value RemoteBraille
		if json.Unmarshal([]byte(raw), &value) == nil {
			t.Fatal("invalid Braille decoded", raw)
		}
	}
}

func cellsOf(n int) []int {
	cells := make([]int, n)
	for i := range cells {
		cells[i] = 255
	}
	return cells
}

func TestRemoteBrailleRequestCellsFitCallBound(t *testing.T) {
	atCap := RemoteBraille{Op: "cells", Cells: cellsOf(RemoteBrailleRequestMaxCells)}
	overCap := RemoteBraille{Op: "cells", Cells: cellsOf(RemoteBrailleRequestMaxCells + 1)}
	atMax := RemoteBraille{Op: "cells", Cells: cellsOf(RemoteBrailleMaxCells)}
	overMax := RemoteBraille{Op: "cells", Cells: cellsOf(RemoteBrailleMaxCells + 1)}
	// Request direction (child call, 8192-byte params bound).
	if !ValidRemoteBrailleFor("controller", true, atCap) || ValidRemoteBrailleFor("controller", true, overCap) {
		t.Fatal("request-direction cells cap not enforced at boundary")
	}
	request := RemoteBrailleRequest{
		RemoteOperation: RemoteOperation{Lease: strings.Repeat("a", 32), Epoch: math.MaxUint64, Sequence: math.MaxUint64},
		Braille:         atCap,
	}
	if !ValidRemoteBrailleRequest(request) {
		t.Fatal("request at cap rejected")
	}
	data, err := json.Marshal(request)
	if err != nil || len(data) > 8192 {
		t.Fatalf("worst-case request at cap = %d bytes, err %v", len(data), err)
	}
	request.Braille = overCap
	if ValidRemoteBrailleRequest(request) {
		t.Fatal("request over cap accepted")
	}
	if raw, _ := json.Marshal(request); json.Unmarshal(raw, &RemoteBrailleRequest{}) == nil {
		t.Fatal("over-cap request decoded")
	}
	// Event direction (host frame, 64KiB bound) keeps the larger cap.
	if !ValidRemoteBrailleFor("controlled", false, atMax) || !ValidRemoteBraille(atMax) {
		t.Fatal("event-direction cells at max rejected")
	}
	if ValidRemoteBraille(overMax) || ValidRemoteBrailleFor("controlled", false, overMax) {
		t.Fatal("cells over max accepted")
	}
	event, err := json.Marshal(SessionEvent{Sequence: math.MaxUint64, Kind: "remote.braille", Lease: strings.Repeat("a", 32), Epoch: math.MaxUint64, Braille: &atMax})
	if err != nil || len(event) > 64*1024 {
		t.Fatalf("worst-case event at max = %d bytes, err %v", len(event), err)
	}
}
