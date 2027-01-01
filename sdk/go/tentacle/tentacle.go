// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

// Package tentacle implements the experimental command, presentation and interaction SDK.
// It has no reader, input, or output backend dependencies.
package tentacle

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"git.stormux.org/storm/cthulhu/internal/config"
	"io"
	"slices"
	"strconv"
	"sync"

	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
)

type Binding struct {
	Layout string `json:"layout"`
	Scope  string `json:"scope"`
	Key    string `json:"key"`
}

// Presentation returns independent plain-text speech and braille messages.
// Declare Command.Presentation and obtain the local host grant before using it.
// Uninterruptible protects accepted speech through ordinary input/focus changes;
// session revocation and core lifecycle/output policy still take precedence.
type Extensions = tentaclewire.Extensions
type PreferencePage = tentaclewire.PreferencePage
type QuickSetting = tentaclewire.QuickSetting
type ReaderRequest = tentaclewire.ReaderRequest
type RemoteRequest = tentaclewire.RemoteRequest
type ReaderState = tentaclewire.ReaderState
type ExtensionEvent = tentaclewire.ExtensionEvent
type SpeechConfiguration = tentaclewire.SpeechConfiguration
type Voice = config.Voice
type VoiceFamily = config.VoiceFamily

type Presentation = tentaclewire.Presentation

// Interaction requires the explicit interaction grant as well as presentation.
func ValidApplication(value string) bool { return tentaclewire.ValidApplication(value) }

type Automation = tentaclewire.Automation
type AutomationAction = tentaclewire.AutomationAction
type Interaction = tentaclewire.Interaction
type Submission = tentaclewire.Submission
type Item = tentaclewire.Item
type Form = tentaclewire.Form

// Element.Secret masks transient Entry controls; it is not supported in
// persistent PreferencePage controls. Submitted Value.Text remains sensitive.
type Element = tentaclewire.Element
type ListItem = tentaclewire.FormItem
type Value = tentaclewire.Value

// FileFilter suggests a file type for a File control; see Element.Filters.
type FileFilter = tentaclewire.FileFilter

// MaxClipboardBytes bounds the text of an explicit interaction clipboard write.
const MaxClipboardBytes = tentaclewire.MaxClipboardBytes

// Editor and File need a reader that knows them; older readers reject the
// whole form, so a Tentacle should tell the user to update Cthulhu.
const (
	List     = tentaclewire.List
	Entry    = tentaclewire.Entry
	CheckBox = tentaclewire.CheckBox
	Button   = tentaclewire.Button
	Editor   = tentaclewire.Editor
	File     = tentaclewire.File
)

// Handlers may run concurrently. Cancellation applies to the entire session;
// check ctx before side effects. Returning an error produces a generic RPC error,
// never the error text (which may contain private data).
type Handler func(ctx context.Context, arguments json.RawMessage) (any, error)

type Command struct {
	Application  string    `json:"application,omitempty"`
	Automation   bool      `json:"automation,omitempty"`
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Description  string    `json:"description"`
	Bindings     []Binding `json:"bindings,omitempty"`
	Presentation bool      `json:"presentation,omitempty"`
	Interaction  bool      `json:"interaction,omitempty"`
	// Settings exposes this interactive command through global Preferences.
	// Register at most one; its handler opens a form without requiring arguments.
	Reader   bool    `json:"reader,omitempty"`
	Settings bool    `json:"settings,omitempty"`
	Handle   Handler `json:"-"`
}

var ErrProtocol = tentaclewire.ErrProtocol

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      string          `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

// Serve owns the streams and closes them on return. Use stdin/stdout in a
// dedicated child process and exit when Serve returns. Shutdown/EOF cancels all
// handlers and waits for them; the host kills a child that ignores cancellation.
// Never print to stdout. Command declarations must remain unchanged during Serve.
func Serve(input io.ReadCloser, output io.WriteCloser, commands []Command) error {
	return serve(input, output, commands, nil, nil)
}

// ServeWithExtensions declares session-owned preferences pages and quick settings.
func ServeWithExtensions(input io.ReadCloser, output io.WriteCloser, commands []Command, extensions Extensions) error {
	if err := tentaclewire.ValidateExtensions(extensions); err != nil {
		return err
	}
	return serve(input, output, commands, &extensions, nil)
}

func serve(input io.ReadCloser, output io.WriteCloser, commands []Command, extensions *Extensions, client *SessionClient) error {
	ctx, cancel := context.WithCancel(context.Background())
	var workers sync.WaitGroup
	var writeMutex sync.Mutex
	clientStarted := false
	defer func() {
		cancel()
		input.Close()
		output.Close()
		if clientStarted {
			client.mu.Lock()
			client.active = false
			client.pending = nil
			close(client.events)
			client.mu.Unlock()
		}
		workers.Wait()
		if clientStarted {
			for len(client.outbound) != 0 {
				<-client.outbound
			}
		}
	}()
	if client != nil {
		if !client.start(ctx, func() { cancel(); input.Close(); output.Close() }) {
			return ErrProtocol
		}
		clientStarted = true
		workers.Add(1)
		go func() { defer workers.Done(); client.write(output) }()
	}
	handlers := make(map[string]Handler)
	readerCommands := make(map[string]bool)
	if len(commands) == 0 || len(commands) > 32 {
		return ErrProtocol
	}
	settings := false
	for _, command := range commands {
		if command.Application != "" && !tentaclewire.ValidApplication(command.Application) || command.Automation && (command.Application == "" || !command.Interaction) || command.Reader && !command.Interaction || command.Settings && (!command.Interaction || !command.Presentation || settings) || command.ID == "" || command.Handle == nil || handlers[command.ID] != nil {
			return ErrProtocol
		}
		settings = settings || command.Settings
		handlers[command.ID] = command.Handle
		// Form submissions can carry an editor's text, so interactive
		// commands get the larger reader limit.
		readerCommands[command.ID] = command.Reader || command.Interaction
	}
	writeReply := func(id string, value any, failed bool, release func()) error {
		reply := map[string]any{"jsonrpc": "2.0", "id": id, "result": value}
		if failed {
			delete(reply, "result")
			reply["error"] = map[string]any{"code": -32603, "message": "Command failed"}
		}
		frame, err := json.Marshal(reply)
		if err != nil || len(frame) > tentaclewire.MaxFrameBytes || tentaclewire.ValidateJSON(frame) != nil {
			frame, _ = json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id,
				"error": map[string]any{"code": -32603, "message": "Invalid or oversized result"}})
		}
		if client != nil {
			if release != nil {
				release()
			}
			return client.enqueue(append(frame, '\n'))
		}
		writeMutex.Lock()
		defer writeMutex.Unlock()
		// A completed reply may reach the host before Write returns. Release
		// its handler slot first, with at most one additional serialized writer.
		if release != nil {
			release()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, err = output.Write(append(frame, '\n'))
		return err
	}
	reader := bufio.NewReader(input)
	var sequence uint64
	session := ""
	active := false
	slots := make(chan struct{}, 8)
	for {
		frame, err := tentaclewire.ReadFrame(reader)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if client != nil {
			var fields map[string]json.RawMessage
			if tentaclewire.ValidateJSON(frame) != nil || json.Unmarshal(frame, &fields) != nil {
				return ErrProtocol
			}
			if _, reply := fields["method"]; !reply {
				if err := client.acceptReply(frame); err != nil {
					return err
				}
				continue
			}
		}
		var message request
		if tentaclewire.DecodeStrict(frame, &message) != nil || message.JSONRPC != "2.0" {
			return ErrProtocol
		}
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(frame, &fields)
		for key := range fields {
			if key != "jsonrpc" && key != "id" && key != "method" && key != "params" {
				return ErrProtocol
			}
		}
		if _, present := fields["id"]; present && message.ID == "" {
			return ErrProtocol
		}
		if message.ID != "" {
			number, err := strconv.ParseUint(message.ID, 10, 64)
			if err != nil || number <= sequence || strconv.FormatUint(number, 10) != message.ID {
				return ErrProtocol
			}
			sequence = number
		}
		switch message.Method {
		case "initialize":
			var params struct {
				Protocol struct {
					Major *int `json:"major"`
					Minor *int `json:"minor"`
				} `json:"protocol"`
				Session      string   `json:"session"`
				APIs         []string `json:"apis"`
				Capabilities []string `json:"capabilities"`
			}
			if session != "" || message.ID == "" || tentaclewire.DecodeStrict(message.Params, &params) != nil ||
				params.Protocol.Major == nil || params.Protocol.Minor == nil || *params.Protocol.Major != 1 || (*params.Protocol.Minor != 0 && *params.Protocol.Minor != 1) || params.Session == "" || len(params.Session) > 128 ||
				!tentaclewire.ValidNegotiation(*params.Protocol.Minor, params.APIs, params.Capabilities) || *params.Protocol.Minor == 1 && params.Capabilities == nil || (client != nil) != (*params.Protocol.Minor == 1) {
				return ErrProtocol
			}
			for _, command := range commands {
				if command.Application != "" && !slices.Contains(params.APIs, "application-bindings") || command.Automation && (!slices.Contains(params.APIs, "automation") || !slices.Contains(params.Capabilities, "automation")) || command.Presentation && !slices.Contains(params.APIs, "presentation") || command.Interaction && (!command.Presentation || !slices.Contains(params.APIs, "interaction")) || command.Reader && !slices.Contains(params.APIs, "reader-settings") {
					return ErrProtocol
				}
			}
			if extensions != nil && !slices.Contains(params.APIs, "reader-settings") {
				return ErrProtocol
			}
			session = params.Session
			registration := map[string]any{"protocol": params.Protocol, "session": session, "commands": commands}
			if extensions != nil {
				registration["extensions"] = extensions
			}
			if err := writeReply(message.ID, registration, false, nil); err != nil {
				return err
			}
		case "initialized":
			var params struct {
				Session string `json:"session"`
			}
			if session == "" || active || message.ID != "" || tentaclewire.DecodeStrict(message.Params, &params) != nil || params.Session != session {
				return ErrProtocol
			}
			active = true
			if client != nil {
				client.mu.Lock()
				client.active = true
				client.mu.Unlock()
			}
		case "session.event":
			if !active || message.ID != "" || client == nil {
				return ErrProtocol
			}
			if err := client.acceptEvent(message.Params); err != nil {
				return err
			}
		case "command.invoke":
			var params struct {
				Command   string          `json:"command"`
				Arguments json.RawMessage `json:"arguments"`
			}
			if !active || message.ID == "" || tentaclewire.DecodeStrict(message.Params, &params) != nil || len(params.Arguments) == 0 || len(params.Arguments) > commandArgumentLimit(readerCommands[params.Command]) || handlers[params.Command] == nil {
				return ErrProtocol
			}
			select {
			case slots <- struct{}{}:
			default:
				return tentaclewire.ErrLimit
			}
			workers.Add(1)
			go func(id string, handler Handler, arguments json.RawMessage) {
				defer workers.Done()
				released := false
				release := func() {
					if !released {
						<-slots
						released = true
					}
				}
				defer release()
				value, err := callHandler(ctx, handler, arguments)
				if writeReply(id, value, err != nil, release) != nil {
					cancel()
					input.Close()
				}
			}(message.ID, handlers[params.Command], params.Arguments)
		case "shutdown":
			if message.ID != "" || (len(message.Params) != 0 && string(message.Params) != "null") {
				return ErrProtocol
			}
			return nil
		default:
			return ErrProtocol
		}
	}
}

func callHandler(ctx context.Context, handler Handler, arguments json.RawMessage) (value any, err error) {
	defer func() {
		if recover() != nil {
			value = nil
			err = errors.New("command panicked")
		}
	}()
	return handler(ctx, arguments)
}

func commandArgumentLimit(reader bool) int {
	if reader {
		return 48 * 1024
	}
	return 16 * 1024
}
