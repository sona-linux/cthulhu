// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package preferences

/*
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"git.stormux.org/storm/cthulhu/internal/config"
	ui "git.stormux.org/storm/screenreader-common/internalui"
	"git.stormux.org/storm/screenreader-common/voiceprofiles"
	"unsafe"
)

func (session *uiSession) populate_profiles(index int) {
	if !session.wineEditable {
		return
	}
	C.prefs_profiles_clear()
	for _, p := range session.profiles.Profiles {
		name := C.CString(p.Name)
		C.prefs_profiles_append(name)
		C.free(unsafe.Pointer(name))
	}
	C.prefs_profiles_select(C.int(index), C.int(len(session.profiles.Profiles)))
}

func (session *uiSession) profile_action(action int) {
	index := int(C.prefs_profiles_selected())
	if action == 32 {
		session.profiles = session.profiles.Remove(index)
		session.populate_profiles(index)
		return
	}
	if action == 33 {
		if index < 0 || index >= len(session.profiles.Profiles) {
			return
		}
		values, err := session.getValues()
		if err != nil {
			status(err.Error(), true)
			return
		}
		settings := primary_settings(values)
		next, err := config.Apply_primary_voice(settings, session.profiles.Profiles[index])
		if err != nil {
			status(err.Error(), true)
			return
		}
		session.activeVoiceType = 0
		session.setSpeechVoice(FromSettings(next))
		preview := profile_preview_values(values, next)
		session.profilePreview = &preview
		return
	}
	values, err := session.getValues()
	if err != nil {
		status(err.Error(), true)
		return
	}
	settings := primary_settings(values)
	p := config.Primary_voice(settings)
	p.Name = ""
	if p.Device == "" {
		p.Device = "/dev/ttyUSB0"
	}
	if p.BaudRate == 0 {
		p.BaudRate = 9600
	}
	if action == 31 {
		if index < 0 || index >= len(session.profiles.Profiles) {
			return
		}
		p = session.profiles.Profiles[index]
	} else {
		index = -1
	}
	drivers := []voiceprofiles.Driver{}
	for _, d := range voiceprofiles.Drivers() {
		if d.ID != "dectalk-usb" {
			drivers = append(drivers, d)
		}
	}
	session.profileEditor = voiceprofiles.New_editor(p, drivers, session.catalog)
	session.profileBase = values
	session.profileVoice = nil
	session.profileIndex = index
	session.profileControls = session.profileEditor.Form().Tabs[0].Controls
	C.prefs_profile_begin()
	for row, c := range session.profileControls {
		id, label := C.CString(c.ID), C.CString(c.Label)
		C.prefs_profile_control(id, label, C.int(c.Kind), C.int(row), C.int(c.MaxLength), C.double(c.Min), C.double(c.Max), C.double(c.Step))
		C.free(unsafe.Pointer(id))
		C.free(unsafe.Pointer(label))
		set_profile_control(c)
	}
	C.prefs_profile_show()
}

func set_profile_control(c ui.Control) {
	id, text := C.CString(c.ID), C.CString(c.Text)
	defer C.free(unsafe.Pointer(id))
	defer C.free(unsafe.Pointer(text))
	if c.Kind == ui.ComboBox {
		C.prefs_profile_clear(id)
		for _, option := range c.Choices {
			label := C.CString(option.Label)
			C.prefs_profile_option(id, label)
			C.free(unsafe.Pointer(label))
		}
	}
	C.prefs_profile_set(id, C.int(c.Kind), text, C.double(c.Number), C.int(c.Selected), boolean(c.Hidden))
}

// set_profile_state updates a combo's selection and visibility in place.
func set_profile_state(c ui.Control) {
	id, text := C.CString(c.ID), C.CString(c.Text)
	defer C.free(unsafe.Pointer(id))
	defer C.free(unsafe.Pointer(text))
	C.prefs_profile_set(id, C.int(c.Kind), text, C.double(c.Number), C.int(c.Selected), boolean(c.Hidden))
}

func same_choices(a, b []ui.Choice) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index].ID != b[index].ID || a[index].Label != b[index].Label {
			return false
		}
	}
	return true
}

func (session *uiSession) profile_tick() bool {
	if session.profileEditor == nil {
		return false
	}
	values := map[string]ui.Control{}
	for _, c := range session.profileControls {
		id := C.CString(c.ID)
		switch c.Kind {
		case ui.Entry:
			c.Text = C.GoString(C.prefs_profile_text(id))
		case ui.Number:
			c.Number = float64(C.prefs_profile_number(id))
		case ui.ComboBox:
			c.Selected = int(C.prefs_profile_selected(id))
		}
		C.free(unsafe.Pointer(id))
		values[voiceprofiles.PageID+"."+c.ID] = c
	}
	for _, c := range session.profileEditor.Refresh(values) {
		// Hidden entries retain their edited contents; only combo choices change.
		if c.Kind == ui.Entry {
			c.Text = values[voiceprofiles.PageID+"."+c.ID].Text
		}
		// Rebuilding the combo the user is changing moves GTK focus out of
		// it. Like the main speech page, refill only lists that changed.
		if old := values[voiceprofiles.PageID+"."+c.ID]; c.Kind != ui.ComboBox || !same_choices(old.Choices, c.Choices) {
			set_profile_control(c)
		} else if old.Selected != c.Selected || old.Hidden != c.Hidden {
			set_profile_state(c)
		}
		values[voiceprofiles.PageID+"."+c.ID] = c
		for index, old := range session.profileControls {
			if old.ID == c.ID {
				session.profileControls[index] = c
				break
			}
		}
	}
	session.preview_profile(values)
	response := int(C.prefs_profile_response())
	if response == 0 {
		return true
	}
	if response == 1 {
		p, err := session.profileEditor.Read(values)
		if err == nil {
			session.profiles, err = session.profiles.Put(session.profileIndex, p)
			if err == nil && session.profileIndex < 0 {
				session.profileIndex = len(session.profiles.Profiles) - 1
			}
		}
		if err != nil {
			text := C.CString(err.Error())
			C.prefs_profile_status(text)
			C.free(unsafe.Pointer(text))
			return true
		}
	}
	C.prefs_profile_close()
	session.profileEditor = nil
	session.profileVoice = nil
	// Both Save and Cancel return to the unchanged parent speech draft.
	preview := session.profileBase
	session.profilePreview = &preview
	session.populate_profiles(max(0, session.profileIndex))
	return true
}

func (session *uiSession) preview_profile(values map[string]ui.Control) {
	profile, err := session.profileEditor.Read(values)
	if err != nil || session.profileVoice != nil && voiceprofiles.Same_voice(*session.profileVoice, profile) {
		return
	}
	next, err := config.Apply_primary_voice(primary_settings(session.profileBase), profile)
	if err != nil {
		return // Incomplete or unsupported edits retain the working voice.
	}
	preview := profile_preview_values(session.profileBase, next)
	session.profileVoice = &profile
	session.profilePreview = &preview
}

// Profile previews change only primary speech. The parent form and its other
// voice drafts remain intact and are restored when the child editor closes.
func profile_preview_values(base Values, settings config.Settings) Values {
	voice := FromSettings(settings)
	base.Rate, base.Pitch, base.Volume = voice.Rate, voice.Pitch, voice.Volume
	base.SpeechServerFactory = voice.SpeechServerFactory
	base.SpeechOutputModule = voice.SpeechOutputModule
	base.HardwareSpeechDevice = voice.HardwareSpeechDevice
	base.HardwareSpeechBaudRate = voice.HardwareSpeechBaudRate
	base.SpeechVoiceFamily = voice.SpeechVoiceFamily
	base.VoiceType = "default"
	return base
}

func primary_settings(values Values) config.Settings {
	settings := config.DefaultSettings()
	settings.SpeechServerFactory = values.SpeechServerFactory
	settings.SpeechOutputModule = values.SpeechOutputModule
	settings.HardwareSpeechDevice = values.HardwareSpeechDevice
	settings.HardwareSpeechBaudRate = values.HardwareSpeechBaudRate
	settings.DefaultVoice = config.Voice{Rate: values.Rate, AveragePitch: values.Pitch, Gain: values.Volume, Family: values.SpeechVoiceFamily}
	settings.UppercaseVoice = values.UppercaseVoice
	settings.HyperlinkVoice = values.HyperlinkVoice
	settings.SystemVoice = values.SystemVoice
	settings.UseCustomEchoVoice = values.UseCustomEchoVoice
	settings.UseCustomEchoSpeechServer = values.UseCustomEchoSpeechServer
	return settings
}
