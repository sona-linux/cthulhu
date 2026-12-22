// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/presentation"
	commonui "git.stormux.org/storm/screenreader-common/internalui"
)

func TestTypingEchoFollowsKeyEchoSettings(t *testing.T) {
	off := typingEcho(presentation.Options{EnableEchoByCharacter: true, EnableEchoByWord: true})
	if off.Character != nil || off.Word || off.Sentence {
		t.Fatalf("key echo off still echoes in reader forms: %+v", off)
	}
	letters := typingEcho(presentation.Options{EnableKeyEcho: true, EnableAlphabeticKeys: true, EnableEchoByWord: true})
	if letters.Character == nil || !letters.Character('a') || letters.Character('5') || !letters.Word || letters.Sentence {
		t.Fatalf("key categories not honored: %+v", letters)
	}
	characters := typingEcho(presentation.Options{EnableKeyEcho: true, EnableEchoByCharacter: true, EnableEchoBySentence: true})
	if !characters.Character('5') || !characters.Sentence {
		t.Fatalf("character and sentence echo not honored: %+v", characters)
	}
}

type nestedUITestKeys struct {
	uiTestKeys
	nested atomic.Bool
}

func (keys *nestedUITestKeys) BeginNestedUI(ctx context.Context, localOnly bool) (uint64, error) {
	if localOnly {
		return 0, errors.New("local approval input unavailable")
	}
	keys.nested.Store(true)
	return keys.BeginInternalUI(ctx)
}

func TestInternalUINestedFileBrowserEscape(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	keys := &nestedUITestKeys{}
	output := &ocrTestOutput{speech: make(chan speechRequest, 16)}
	ui := &internalUI{keys: keys, speech: output, gate: &focusGate{}, events: make(chan input.CommandEvent, 16), requests: make(chan internalUIRequest, 1), done: make(chan struct{})}
	go ui.run(ctx)
	defer func() { cancel(); <-ui.done }()
	form := commonui.Form{Type: commonui.FlatForm, Title: "Attach", Tabs: []commonui.Tab{{ID: "page", Label: "Page", Controls: []commonui.Control{
		{ID: "file", Label: "File", Kind: commonui.File, Text: t.TempDir()},
		{ID: "ok", Label: "OK", Kind: commonui.Button, Action: "ok"},
	}}}}
	result, err := ui.OpenUI(ctx, form, false)
	if err != nil || !keys.nested.Load() {
		t.Fatalf("nested capture: %v", err)
	}
	key := func(symbol uint32) {
		ui.Handle(input.CommandEvent{Command: input.InternalUIKey, UISession: 1, Chord: input.CommandChord{Symbol: symbol}})
	}
	waitSpeech := func(want string) {
		t.Helper()
		for {
			select {
			case got := <-output.speech:
				if strings.Contains(got.Text, want) {
					return
				}
			case <-ctx.Done():
				t.Fatalf("missing speech %q", want)
			}
		}
	}
	key(0xff0d)
	waitSpeech("choose a file")
	key(0xff1b)
	waitSpeech("Cancelled")
	if keys.InternalUISession() != 1 {
		t.Fatal("closing the browser revoked the parent capture")
	}
	key(0xff1b)
	select {
	case got := <-result:
		if !got.Cancelled || got.Err != nil || keys.InternalUISession() != 0 {
			t.Fatalf("parent cancellation: %+v", got)
		}
	case <-ctx.Done():
		t.Fatal("parent form did not close")
	}
}

func TestInternalUIEditorPastesLargeClipboard(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	dir := t.TempDir()
	text := strings.Repeat("a", 40000) + "\nsecond line"
	fixture := filepath.Join(dir, "clipboard")
	if err := os.WriteFile(fixture, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "xclip"), []byte("#!/bin/sh\nexec /bin/cat \"$READER_UI_CLIPBOARD_FIXTURE\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("READER_UI_CLIPBOARD_FIXTURE", fixture)
	if _, err := readInternalClipboard(ctx, 32768); err == nil {
		t.Fatal("single-line clipboard bound was ignored")
	}
	keys := &uiTestKeys{}
	output := &ocrTestOutput{speech: make(chan speechRequest, 16)}
	ui := &internalUI{keys: keys, speech: output, gate: &focusGate{}, events: make(chan input.CommandEvent, 16), requests: make(chan internalUIRequest, 1), done: make(chan struct{})}
	go ui.run(ctx)
	defer func() { cancel(); <-ui.done }()
	form := commonui.Form{Type: commonui.FlatForm, Title: "Message", Tabs: []commonui.Tab{{ID: "page", Label: "Page", Controls: []commonui.Control{
		{ID: "body", Label: "Body", Kind: commonui.Editor},
		{ID: "ok", Label: "OK", Kind: commonui.Button, Action: "ok"},
	}}}}
	result, err := ui.OpenUI(ctx, form, false)
	if err != nil {
		t.Fatal(err)
	}
	ui.Handle(input.CommandEvent{Command: input.InternalUIKey, UISession: 1, Chord: input.CommandChord{Symbol: 'v', Modifiers: 4}, Text: "v"})
	for _, symbol := range []uint32{0xff09, 0xff0d} {
		ui.Handle(input.CommandEvent{Command: input.InternalUIKey, UISession: 1, Chord: input.CommandChord{Symbol: symbol}})
	}
	select {
	case got := <-result:
		if got.Err != nil || got.Cancelled || got.Activated != "ok" || got.Controls["page.body"].Text != text {
			t.Fatal("large editor paste did not reach submitted form")
		}
	case <-ctx.Done():
		t.Fatal("editor did not submit")
	}
}
