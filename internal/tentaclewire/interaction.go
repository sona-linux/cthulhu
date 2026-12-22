// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentaclewire

import (
	"bytes"
	"encoding/json"
	"slices"
	"unicode"
	"unicode/utf8"
)

// MaxClipboardBytes bounds an explicit clipboard write. Multiline form
// messages can exceed the speech/Braille limit, while the frame still limits
// their encoded JSON size.
const MaxClipboardBytes = 48 * 1024

// Interaction is an opt-in command result. The host runs forms outside the
// bounded RPC deadline and invokes Next with the submitted values. Poll is a
// registered command sampled once per second while the form remains open.
// A polling reply may announce a changed status, replace the form, request
// reader-owned consent, or finish with a verified background lease.
type Interaction struct {
	Automation *Automation `json:"automation,omitempty"`
	Presentation
	Form *Form  `json:"form,omitempty"`
	Next string `json:"next,omitempty"`
	Poll string `json:"poll,omitempty"`
	// Source is "focus" or "clipboard", or with the screen-capture grant
	// "window", "desktop" or "object"; the item is supplied to Next.
	Source    string         `json:"source,omitempty"`
	Clipboard *string        `json:"clipboard,omitempty"`
	Done      bool           `json:"done,omitempty"`
	Reader    *ReaderRequest `json:"reader,omitempty"`
	Remote    *RemoteRequest `json:"remote,omitempty"`
	// RemoteBackground ends this interaction while retaining an already-open
	// lease owned by this process session. It grants no new access or lifetime.
	RemoteBackground *RemoteLease `json:"remote_background,omitempty"`
}

// RemoteRequest asks the reader for local consent or to resume an approved
// assistant task. It can target only the requesting process session.
type RemoteRequest struct {
	Role           string       `json:"role"`
	Grants         []string     `json:"grants,omitempty"`
	OptionalGrants []string     `json:"optional_grants,omitempty"`
	Resume         *RemoteLease `json:"resume,omitempty"`
}

type Submission struct {
	Activated string           `json:"activated,omitempty"`
	Values    map[string]Value `json:"values,omitempty"`
	Cancelled bool             `json:"cancelled,omitempty"`
	Item      *Item            `json:"item,omitempty"`
	Error     string           `json:"error,omitempty"`
	Reader    *ReaderState     `json:"reader,omitempty"`
	Remote    *SessionEvent    `json:"remote,omitempty"`
}

// Item is a single copied value, without accessible identities or native handles.
type Item struct {
	Temporary bool   `json:"-"` // Host-only ownership of materialized clipboard data.
	Text      string `json:"text,omitempty"`
	Path      string `json:"path,omitempty"`
}

func DecodeInteraction(data []byte) (Interaction, error) {
	var value Interaction
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || fields == nil {
		return value, ErrProtocol
	}
	for _, field := range fields {
		if bytes.Equal(bytes.TrimSpace(field), []byte("null")) {
			return value, ErrProtocol
		}
	}
	if err := DecodeStrict(data, &value); err != nil {
		return value, err
	}
	if value.Speech != "" || value.Braille != "" {
		message, _ := json.Marshal(value.Presentation)
		if _, err := DecodePresentation(message); err != nil {
			return value, err
		}
	} else if value.Uninterruptible {
		return value, ErrProtocol
	}
	if value.Clipboard != nil && (!utf8.ValidString(*value.Clipboard) || len(*value.Clipboard) > MaxClipboardBytes) {
		return value, ErrLimit
	}
	if value.Source != "" && value.Source != "focus" && value.Source != "clipboard" && !ValidAssistantSource(value.Source) {
		return value, ErrProtocol
	}
	if value.Automation != nil {
		if !ValidAutomation(*value.Automation) || !value.Done || value.Next != "" || value.Poll != "" || value.Form != nil || value.Source != "" || value.Clipboard != nil || value.Reader != nil || value.Remote != nil || value.RemoteBackground != nil || value.Uninterruptible {
			return value, ErrProtocol
		}
	} else if value.RemoteBackground != nil {
		if len(value.RemoteBackground.Lease) != 32 || value.RemoteBackground.Epoch == 0 || !value.Done || value.Next != "" || value.Poll != "" || value.Form != nil || value.Source != "" || value.Clipboard != nil || value.Reader != nil || value.Remote != nil || value.Uninterruptible {
			return value, ErrProtocol
		}
	} else if value.Remote != nil {
		if !ValidRemoteRequest(*value.Remote) || value.Next == "" || value.Reader != nil || value.Form != nil || value.Source != "" || value.Poll != "" || value.Clipboard != nil || value.Done {
			return value, ErrProtocol
		}
	} else if value.Reader != nil {
		if ValidateReaderRequest(*value.Reader) != nil || value.Form != nil || value.Source != "" || value.Poll != "" || value.Clipboard != nil || value.Done || value.Reader.Snapshot && value.Next == "" {
			return value, ErrProtocol
		}
	} else if value.Form != nil {
		for _, element := range value.Form.Elements {
			if !validFormText(element.Label) || !validFormText(element.ID) {
				return value, ErrProtocol
			}
			for _, item := range element.Items {
				if !validFormText(item.Label) || !validFormText(item.ID) {
					return value, ErrProtocol
				}
			}
		}
		if !validFormText(value.Form.Title) {
			return value, ErrProtocol
		}
		if _, err := NewSession(*value.Form); err != nil {
			return value, ErrProtocol
		}
		if value.Next == "" || value.Done || value.Source != "" {
			return value, ErrProtocol
		}
	} else if value.Poll != "" || value.Next != "" && value.Source == "" || value.Source != "" && value.Next == "" {
		return value, ErrProtocol
	}
	return value, nil
}

func validFormText(text string) bool {
	if !utf8.ValidString(text) {
		return false
	}
	for _, r := range text {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// Optional grants are offered only when installed; none is approved implicitly.
func ValidRemoteRequest(request RemoteRequest) bool {
	if request.Resume != nil {
		return request.Role == "assistant" && len(request.Grants) == 0 && len(request.OptionalGrants) == 0 &&
			len(request.Resume.Lease) == 32 && request.Resume.Epoch != 0
	}
	combined := slices.Concat(request.Grants, request.OptionalGrants)
	return ValidRoleGrants(request.Role, request.Grants) && ValidRoleGrants(request.Role, combined)
}
