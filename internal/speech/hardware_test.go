// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package speech

import "testing"

func TestHardwareProtocolsUseCommonEncoding(t *testing.T) {
	// Voices use Speech Dispatcher's -100..100 scale, like the common protocol.
	rate, pitch, volume := 100.0, 100.0, 100.0
	voice := HardwareVoice{Rate: &rate, Pitch: &pitch, Volume: &volume}
	for _, synth := range []string{"litetalk", "doubletalk", "tripletalk", "dectalk"} {
		want := "\x019S\x0199P\x019VHello    !\r"
		if synth == "dectalk" {
			want = "[:ra 650][:dv ap 350][:dv g5 86]Hello    !\x0b"
		}
		if got := string(hardware_bytes(synth, "Hello\n\x01é猫!", voice)); got != want {
			t.Fatalf("%s: got %q, want %q", synth, got, want)
		}
	}
	rate, pitch, volume = -100, -100, -100
	if got := string(hardware_bytes("dectalk", "Low", voice)); got != "[:ra 75][:dv ap 50][:dv g5 60]Low\x0b" {
		t.Fatal(got)
	}
	rate, pitch, volume = 0, 0, 0
	if got := string(hardware_bytes("litetalk", "Middle", voice)); got != "\x014S\x0150P\x014VMiddle\r" {
		t.Fatal(got)
	}
}

func TestDECtalkUsesCommonMidpointAndFiltersCommands(t *testing.T) {
	rate, pitch, volume := 0.0, 0.0, 0.0
	voice := HardwareVoice{Rate: &rate, Pitch: &pitch, Volume: &volume}
	want := "[:ra 180][:dv ap 122][:dv g5 73]Say [ :dv g5 10]\x0b"
	if got := string(hardware_bytes("dectalk", "Say [:dv g5 10]", voice)); got != want {
		t.Fatalf("%q, want %q", got, want)
	}
}
