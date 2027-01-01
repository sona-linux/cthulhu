// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package preferences

/*
#cgo pkg-config: gtk+-3.0 xkbcommon
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"runtime"
	"strconv"
	"time"
	"unsafe"

	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/glibwake"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/tentacle"
)

//go:embed preferences.ui
var layout string

// Run owns all GTK calls on one OS thread. Its caller supplies private pipes;
// closing the parent pipe closes the window. No widget invokes speech directly.
func Run(ctx context.Context, input io.Reader, output io.Writer) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	loop, err := glibwake.New(ctx)
	if err != nil {
		return err
	}
	defer loop.Close()
	updates := make(chan Response, 1)
	errorsIn := make(chan error, 1)
	go readResponses(ctx, input, updates, errorsIn, loop.Wake)
	var initial Response
	select {
	case initial = <-updates:
	case err := <-errorsIn:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
	if initial.ChooseApplication {
		response, chosen, err := chooseApplication(ctx, loop, updates, errorsIn, output)
		if err != nil || !chosen {
			return err
		}
		initial = response
	}
	xml := C.CString(layout)
	defer C.free(unsafe.Pointer(xml))
	if C.prefs_init(xml) == 0 {
		return errors.New("cannot open GTK preferences on this display")
	}
	defer C.prefs_close()
	if initial.Application != "" {
		name := C.CString(initial.Application)
		C.prefs_set_application(name)
		C.free(unsafe.Pointer(name))
	} else {
		C.prefs_set_global()
	}
	session := &uiSession{catalog: initial.Catalog, speechDefaults: initial.SpeechDefaults, soundThemes: []string{"default", "none"},
		wineEditable: initial.Application == "", application: initial.Application != ""}
	if session.wineEditable {
		C.prefs_profiles_init()
	}
	session.setValues(initial.Values)
	if err := session.setExtensionPages(initial.ExtensionPages); err != nil {
		return err
	}
	tentacles := &tentaclePage{}
	tentacles.populate(initial.Tentacles)
	if initial.Page == "tentacles" {
		C.prefs_tentacle_show_page()
	}
	var tentaclePending *tentacle.ManagementRequest
	C.prefs_voice_changed()
	C.prefs_echo_preview(nil)
	status(initial.Message, false)
	canSave, busy := initial.CanSave, false
	previewPending, previewDirty := false, false
	C.prefs_busy(0, boolean(canSave))
	encoder := json.NewEncoder(output)
	// AT-SPI calls into this GTK process are served by the same event pump.
	// Focus snapshots make several synchronous calls, so the loop sleeps in
	// GLib's poll and answers each one as soon as it arrives. After a
	// response, one non-blocking iteration observes any state it changed.
	waitTimeout := time.Duration(-1)
	tentaclesVisible := false
	for {
		visible := C.prefs_tentacle_page_visible() != 0
		if visible && !tentaclesVisible {
			tentacles.showRepositoryNotice()
			if snapshot := tentacles.snapshot; snapshot != nil && snapshot.AutomaticChecks && !snapshot.Suppressed && time.Since(snapshot.LastCheck) >= tentacle.UpdateCheckStaleAfter {
				if err := encoder.Encode(Request{Tentacle: &tentacle.ManagementRequest{Action: "check-stale"}}); err != nil {
					return err
				}
			}
		}
		tentaclesVisible = visible
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-errorsIn:
			return err
		case response := <-updates:
			waitTimeout = 0
			if response.ExtensionsOnly {
				if err := session.setExtensionPages(response.ExtensionPages); err != nil {
					return err
				}
				continue
			}
			if response.TentaclesOnly {
				// A pending management response brings its own snapshot.
				if tentaclePending == nil && response.Tentacles != nil {
					tentacles.populate(response.Tentacles)
					if C.prefs_tentacle_page_visible() != 0 {
						tentacles.showRepositoryNotice()
					}
				}
				continue
			}
			if response.Present {
				if response.Page == "tentacles" {
					C.prefs_tentacle_show_page()
				}
				C.prefs_present()
				continue
			}
			if response.Preview {
				previewPending = false
				if !response.Accepted {
					if session.profileEditor != nil {
						message := C.CString(response.Message)
						C.prefs_profile_status(message)
						C.free(unsafe.Pointer(message))
					} else {
						status(response.Message, true)
					}
				}
				continue
			}
			if response.Close {
				return nil
			}
			if tentaclePending != nil {
				settingsOpened := tentaclePending.Action == "settings" && response.Accepted
				// Management commits independently of the ordinary settings draft.
				// Its response does not contain Values or CanSave.
				if response.Tentacles != nil {
					tentacles.populate(response.Tentacles)
					if response.Accepted {
						tentacles.accepted(tentaclePending)
					}
				}
				quiet := quietTentacleAction(tentaclePending.Action)
				tentaclePending, busy = nil, false
				C.prefs_busy(0, boolean(canSave))
				if !settingsOpened {
					// The update check checkbox keeps focus; its result is only shown.
					status(response.Message, !quiet)
				}
				continue
			}
			busy, canSave = false, response.CanSave
			if response.Accepted {
				session.setValues(response.Values)
				if err := session.setExtensionPages(response.ExtensionPages); err != nil {
					return err
				}
				C.prefs_voice_changed()
				C.prefs_echo_preview(nil)
			}
			C.prefs_busy(0, boolean(canSave))
			status(response.Message, !response.Accepted)
		default:
			if err := loop.Wait(waitTimeout); err != nil {
				return err
			}
			waitTimeout = -1
			C.prefs_iterate()
			profileActive := session.profileTick()
			if session.profilePreview != nil && !previewPending && !busy {
				if err := encoder.Encode(Request{Values: *session.profilePreview, Preview: true}); err != nil {
					return err
				}
				session.profilePreview = nil
				previewPending = true
			}
			if profileActive {
				continue
			}
			session.refreshEchoVoices()
			session.refreshSpeechVoices()
			session.refreshKeyBindingLayout()
			action := C.prefs_action()
			if action >= C.PREFS_PROFILE_ADD && action <= C.PREFS_PROFILE_USE && !busy && session.wineEditable {
				session.profileAction(int(action))
				continue
			}
			if action >= C.PREFS_TENTACLE_REPOSITORY_ADD && action <= C.PREFS_TENTACLE_INSTALL_FILE && !busy {
				request, err := tentacles.action(int(action))
				if err != nil {
					status(err.Error(), true)
					continue
				}
				if action == C.PREFS_TENTACLE_REPOSITORY_SELECT {
					tentacles.showRepositoryNotice()
				}
				if request != nil {
					if err := encoder.Encode(Request{Tentacle: request}); err != nil {
						return err
					}
					tentaclePending, busy = request, true
					// Keep the focused Settings button enabled while the internal
					// form takes keyboard ownership without moving native focus.
					if request.Action != "settings" && !quietTentacleAction(request.Action) {
						C.prefs_busy(1, boolean(canSave))
					}
					if request.Action == "install" || request.Action == "install-enable" {
						status("Downloading and checking the tentacle package. Close preferences to cancel before it is saved.", true)
					}
					if request.Action == "upgrade" {
						status("Downloading and checking the tentacle update. Close preferences to cancel.", true)
					}
					if request.Action == "upgrade-all" {
						status(i18n.NFormat("Downloading and installing {0} tentacle update. Close preferences to cancel.", "Downloading and installing {0} tentacle updates. Close preferences to cancel.", len(request.Upgrades), strconv.Itoa(len(request.Upgrades))), true)
					}
					if request.Action == "check-updates" {
						status(i18n.T("Checking repositories for tentacle updates."), true)
					}
					if request.Action == "file-install" || request.Action == "file-install-enable" {
						status("Checking and installing the tentacle package. Close preferences to cancel before it is saved.", true)
					}
				}
				continue
			}
			if action == 8 {
				setTextAttributes(config.DefaultTextAttributes())
				continue
			}
			if action >= 4 && action <= 7 {
				session.editKeyBinding(int(action))
				continue
			}
			if action == 3 {
				// The parent restores any active preview when this helper exits.
				return nil
			}
			if session.wineEditable && C.prefs_wine_changed() != 0 {
				session.refreshWineValidation()
			}
			if C.prefs_voice_changed() != 0 {
				previewDirty = true
			}
			if (action == 1 || action == 2) && !busy {
				values, err := session.getValues()
				if err != nil {
					status(err.Error(), true)
					continue
				}
				drafts, err := session.extensionDrafts()
				if err != nil {
					status(err.Error(), true)
					continue
				}
				request := Request{Values: values, ExtensionPages: drafts, Save: canSave, Close: action == 2}
				data, err := json.Marshal(request)
				if err != nil {
					return err
				}
				if len(data)+1 > initialMessageLimit {
					status("Preferences changes exceed the message limit. Shorten the edited values.", true)
					continue
				}
				if err := encoder.Encode(json.RawMessage(data)); err != nil {
					return err
				}
				busy = true
				previewDirty = false
				session.profilePreview = nil
				C.prefs_busy(1, boolean(canSave))
				continue
			}
			if previewPending || busy {
				continue
			}
			echoPreview := ""
			var echoFocus C.int
			if control := int(C.prefs_echo_preview(&echoFocus)); control != 0 {
				echoPreview = []string{"rate", "pitch", "volume", "synthesizer", "person"}[control-1]
			}
			if !previewDirty && echoPreview == "" {
				continue
			}
			values, err := session.getValues()
			if err != nil {
				status(err.Error(), true)
				previewDirty = false
				continue
			}
			if err := encoder.Encode(Request{Values: values, Preview: true, EchoPreview: echoPreview, EchoPreviewFocus: echoFocus != 0}); err != nil {
				return err
			}
			previewPending = true
			previewDirty = false
		}
	}
}

// quietTentacleAction reports requests that keep keyboard focus where it is,
// such as turning automatic update checks on or off.
func quietTentacleAction(action string) bool {
	return action == "automatic-checks-on" || action == "automatic-checks-off"
}
