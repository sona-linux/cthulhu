// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"log/slog"
	"reflect"
	"testing"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/preferences"
	"git.stormux.org/storm/cthulhu/internal/review"
)

func TestSpeechFlowLivePreferencesChangeFocusDelivery(t *testing.T) {
	settings := config.DefaultSettings()
	settings.EnableSound = false
	live := &liveSettings{}
	live.Store(settings)
	logger := slog.New(slog.DiscardHandler)
	queue := &autocompleteRequestQueue{requests: make(chan speechRequest, 1)}
	presenter := eventPresenter{state: &eventLoopState{}, logger: logger, speech: queue, live: live}
	for _, before := range []bool{false, true, false} {
		values := preferences.FromSettings(settings)
		values.Reading.SpeakRoleBeforeContent = before
		values.Reading.EnablePauseBreaks = !before
		merged, err := values.Merge(settings)
		if err != nil {
			t.Fatal(err)
		}
		live.Store(merged)
		presenter.speak(atspi.NewEvent(atspi.FocusEvent, atspi.Snapshot{Name: "Home", Role: "link"}))
		speaker := &spellingTestSpeaker{}
		worker := newSpeechWorker(logger, speaker)
		if err := worker.deliver(t.Context(), <-queue.requests); err != nil {
			t.Fatal(err)
		}
		want := []string{"Home", "link"}
		if before {
			want = []string{"link Home"}
		}
		if !reflect.DeepEqual(speaker.parts, want) {
			t.Fatalf("before=%v: backend speech = %q, want %q", before, speaker.parts, want)
		}
	}
}

func TestSpeechFlowCaretAncestorRoles(t *testing.T) {
	leaf := atspi.NewSnapshot("/text", "Entire longer label", "static", "", "")
	link := atspi.NewSnapshot("/link", "Entire longer label", "link", "", "")
	link.Visited = true
	settings := config.DefaultSettings()
	settings.Reading.SpeakRoleBeforeContent, settings.Reading.EnablePauseBreaks = true, false
	options := presentationSettingsFromConfig(settings, true)
	for _, command := range []review.DocumentCaretCommand{review.CaretNextLine, review.CaretPreviousWord} {
		queue := &autocompleteRequestQueue{requests: make(chan speechRequest, 1)}
		presentDocumentCaretResult(slog.New(slog.DiscardHandler), queue, review.Result{
			Moved: true, DocumentCaretCommand: command, DocumentCaretText: "Example",
			DocumentPosition: review.DocumentPosition{Snapshot: leaf}, DocumentCaretContext: []atspi.Snapshot{leaf, link},
		}, options)
		if got := <-queue.requests; got.Text != "visited link Example" || got.VoiceType != "hyperlink" || len(got.Chunks) != 0 {
			t.Fatalf("command=%v: speech = %+v", command, got)
		}
	}
}

func TestSpeechFlowSayAllKeepsProgressAndHyperlinkVoice(t *testing.T) {
	for _, pauses := range []bool{false, true} {
		settings := config.DefaultSettings()
		settings.Reading.SpeakRoleBeforeContent, settings.Reading.EnablePauseBreaks = true, pauses
		for _, style := range []string{"line", "sentence"} {
			settings.SayAllStyle = style
			lines := []atspi.DocumentLine{{Contents: []atspi.DocumentContent{
				{Text: "Home", Snapshot: atspi.Snapshot{BusName: ":1.42", Path: "/home", Role: "link"}},
				{Text: "Packages", Snapshot: atspi.Snapshot{BusName: ":1.42", Path: "/packages", Role: "link"}},
			}}}
			var progress []int
			queue := &autocompleteRequestQueue{requests: make(chan speechRequest, 1)}
			presentReadAllResult(slog.New(slog.DiscardHandler), queue, review.Result{
				ReadAllContext: context.Background(), ReadAllLines: lines,
				ReadAllProgress: func(index int) { progress = append(progress, index) },
			}, presentationSettingsFromConfig(settings, true))
			speaker := &PauseWaitSpeaker{}
			worker := newSpeechWorker(slog.New(slog.DiscardHandler), speaker)
			if err := worker.deliver(t.Context(), <-queue.requests); err != nil {
				t.Fatal(err)
			}
			want, voices := []string{"link Home link Packages"}, []string{"hyperlink"}
			if pauses {
				want = []string{"link", "Home", "link", "Packages"}
				voices = []string{"hyperlink", "hyperlink", "hyperlink", "hyperlink"}
			}
			if !reflect.DeepEqual(speaker.parts, want) || !reflect.DeepEqual(speaker.voices, voices) || !reflect.DeepEqual(progress, []int{0}) {
				t.Fatalf("pauses=%v style=%s: speech=%q voices=%q progress=%v", pauses, style, speaker.parts, speaker.voices, progress)
			}
		}
	}
}

func TestSpeechFlowLinkedHeadingStructuralNavigation(t *testing.T) {
	heading := atspi.NewSnapshot("/heading", "Example", "heading", "", "")
	heading.HeadingLevel = 2
	link := atspi.NewSnapshot("/link", "Example", "link", "", "")
	link.Visited = true
	settings := config.DefaultSettings()
	settings.Reading.SpeakRoleBeforeContent, settings.Reading.EnablePauseBreaks = true, false
	queue := &autocompleteRequestQueue{requests: make(chan speechRequest, 1)}
	presentDocumentResult(slog.New(slog.DiscardHandler), queue, review.Result{
		Moved: true, DocumentPosition: review.DocumentPosition{Snapshot: heading, LinkedHeading: &link},
	}, presentationSettingsFromConfig(settings, true))
	if got := <-queue.requests; got.Text != "visited link heading level 2 Example" || got.VoiceType != "hyperlink" {
		t.Fatalf("structural linked heading = %+v", got)
	}
}
