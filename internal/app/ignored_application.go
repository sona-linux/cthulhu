// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"strings"

	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/config"
)

func loadIgnoredApplications(live *liveSettings, path string) error {
	store, err := config.NewStore(path)
	if err != nil {
		return err
	}
	ignored, err := store.IgnoredApplications()
	if err != nil {
		return err
	}
	live.setIgnoredApplications(ignored)
	return nil
}

// setIgnoredApplications publishes the saved list. The event loop reads the
// immutable set; only startup and the preferences worker replace it.
func (live *liveSettings) setIgnoredApplications(applications []string) {
	ignored := make(map[string]bool, len(applications))
	for _, application := range applications {
		ignored[application] = true
	}
	live.ignored.Store(&ignored)
}

func (live *liveSettings) setIgnoredApplication(application string, ignore bool) {
	next := make(map[string]bool)
	if current := live.ignored.Load(); current != nil {
		for name := range *current {
			next[name] = true
		}
	}
	if ignore {
		next[application] = true
	} else {
		delete(next, application)
	}
	live.ignored.Store(&next)
}

// ignoresApplication never matches Cthulhu's own windows, which must stay
// usable to undo the setting.
func (live *liveSettings) ignoresApplication(application string) bool {
	if live == nil || application == "" || strings.HasPrefix(strings.ToLower(application), "cthulhu") {
		return false
	}
	ignored := live.ignored.Load()
	return ignored != nil && (*ignored)[application]
}

// ignoresSource identifies events from an ignored application, focused or not.
func (live *liveSettings) ignoresSource(source atspi.Snapshot) bool {
	application := source.ApplicationName
	if application == "" {
		application = source.ApplicationProcess
	}
	return live.ignoresApplication(application)
}

// ignoresFocus also accepts the native name. Application preferences use it
// for Wine programs and for windows without AT-SPI.
func (titles *windowTitleController) ignoresFocus(event atspi.Event) bool {
	if titles == nil || titles.live == nil {
		return false
	}
	return titles.live.ignoresApplication(titles.applicationForEvent(event)) ||
		event.Foreground.Epoch == titles.state.foregroundState.Epoch && titles.ignoresNative()
}

func (titles *windowTitleController) ignoresNative() bool {
	if titles.source == nil {
		return false
	}
	native := titles.source.ForegroundTitle()
	return native.Epoch == titles.state.foregroundState.Epoch && native.Title.Window != 0 &&
		titles.live.ignoresApplication(native.Title.Application)
}

// syncIgnoredApplication follows the native foreground, so an ignored game
// without AT-SPI is handed its keys, and leaving for a window without AT-SPI
// resumes the reader. An accessible focus can identify the same window by
// another name; that decision stands until the foreground changes.
func (titles *windowTitleController) syncIgnoredApplication() {
	if titles.source == nil || titles.live == nil || titles.gate == nil {
		return
	}
	ignored := titles.ignoresNative()
	epoch := titles.state.foregroundState.Epoch
	if !ignored && epoch == titles.ignoredEpoch {
		return
	}
	titles.ignoredEpoch = epoch
	titles.setIgnored(ignored)
}

func (titles *windowTitleController) setIgnored(ignored bool) {
	if titles.gate.SetIgnored(ignored) && titles.logger != nil {
		titles.logger.Info("ignored application foreground changed", "ignored", ignored)
	}
}
