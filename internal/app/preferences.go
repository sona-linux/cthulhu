// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package app

import (
	"context"
	"log/slog"
	"strings"
	"sync"

	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/input"
	"git.stormux.org/storm/cthulhu/internal/review"
	"git.stormux.org/storm/cthulhu/internal/speech"
	"git.stormux.org/storm/cthulhu/internal/tentacle"
	"git.stormux.org/storm/cthulhu/internal/tentaclewire"
	"git.stormux.org/storm/screenreader-common/quicksettings"
	"git.stormux.org/storm/screenreader-common/voiceprofiles"
)

type speechSettingsUpdater interface {
	UpdateSettings(context.Context, speech.Settings) error
}

type brailleSettingsUpdater interface {
	Configure(context.Context, bool) error
}

// preferencesWorker owns session settings and at most one UI child. Open has a
// capacity-one, coalescing mailbox: repeated commands cannot queue windows or
// block input. The child permits one outstanding apply; messages are capped at
// 512 KiB. Shutdown cancels backend I/O, terminates the child, and joins the worker.
type preferencesWorker struct {
	tentacles           *tentacleRuntime
	logger              *slog.Logger
	stagedReader        *readerTransaction
	extensionRequests   chan readerSettingsCall
	extensions          map[string]*readerExtension
	pageStore           *tentacle.PageStore
	savedPages          tentacle.PageValues
	pageLoadError       error
	speechOverride      *tentaclewire.SpeechConfiguration
	speechOverrideOwner string
	extensionRevision   uint64
	quickMenu           *quicksettings.Menu
	settings            config.Settings
	globalSettings      config.Settings
	appSettings         map[string]config.Settings
	quickSpeech         quickSpeechSettings
	savedVoice          *voiceprofiles.Profile // Global quick settings "Default"; nil when unknown.
	// savedApplications holds each mapped application's saved settings for
	// its quick settings "Default" voice.
	savedApplications       map[string]savedApplicationSettings
	laptopLayout            bool
	activeApp               string
	editApp                 string
	editing                 config.Settings
	editingActive           bool
	choosingApplication     bool
	openPage                string // Preferences page to show first, such as tentacles.
	openTentaclesAfterClose bool   // Preserve an application draft until its window closes.
	updater                 any
	open                    chan string
	applicationChanges      chan string
	done                    chan struct{}
	cancel                  context.CancelFunc
	once                    sync.Once
	live                    *liveSettings
	history                 *speechHistory
	speechWorker            *speechWorker
	refreshHistory          func()
	sound                   soundSettingsUpdater
	geometry                soundGeometryCaptureConfigurer
	preferencesProcess      interface{ SetPreferencesProcess(int) }
	textAttributes          textAttributeCaptureConfigurer
	backgroundProgress      backgroundProgressConfigurer
	bindings                interface {
		SetKeyBindings(context.Context, []input.BindingOverride) error
	}
	letterChange        *letterChange // Pending single letter bindings; nil when settled.
	lettersOffApplied   bool          // What the input backend last accepted.
	braille             brailleSettingsUpdater
	documentReview      *review.Worker
	socket              string
	speechCommands      chan input.Command
	remoteChanges       chan remoteSettingsChange
	announce            func(string)
	announceApply       func(string)
	announceEchoPreview func(string, string)
	catalog             speech.Catalog
	discover            func(context.Context, string) (speech.Catalog, error)
	readSpeechDefaults  func(context.Context, string) (speech.Settings, error)
}

// setGlobalSettings records a new active/global profile and republishes
// its global-only Wine values for the Wine manager. Per-application
// settings are cached separately and never pass through here, so focus
// changes cannot change the governing Wine list.
func (worker *preferencesWorker) setGlobalSettings(settings config.Settings) {
	settings.IgnoreApplication = false
	worker.globalSettings = settings
	if worker.live != nil {
		worker.live.StoreGlobalWine(settings.Wine)
	}
}

// savedApplicationSettings is an application's saved settings and the global
// settings they were saved over.
type savedApplicationSettings struct {
	global, application config.Settings
}

func newPreferencesWorker(logger *slog.Logger, settings config.Settings, updater any) *preferencesWorker {
	saved := config.PrimaryVoice(settings)
	return &preferencesWorker{savedVoice: &saved, logger: logger, settings: settings, globalSettings: settings, appSettings: make(map[string]config.Settings), updater: updater,
		extensionRequests: make(chan readerSettingsCall, 16), extensions: make(map[string]*readerExtension), speechCommands: make(chan input.Command, 16), remoteChanges: make(chan remoteSettingsChange, 16), discover: speech.Discover, readSpeechDefaults: speech.ReadDefaults, open: make(chan string, 1), applicationChanges: make(chan string, 1), done: make(chan struct{})}
}

func (worker *preferencesWorker) Start(ctx context.Context) error {
	ctx, worker.cancel = context.WithCancel(ctx)
	go func() {
		defer close(worker.done)
		defer worker.retireLetterChange()
		for {
			select {
			case <-ctx.Done():
				return
			case <-worker.extensionChanges():
				worker.syncExtensions(ctx)
			case call := <-worker.extensionRequests:
				worker.handleReaderCall(ctx, call, false)
			case command := <-worker.speechCommands:
				worker.handleSpeechCommand(ctx, command)
			case change := <-worker.remoteChanges:
				change.result <- worker.applyRemoteChange(ctx, change)
			case application := <-worker.applicationChanges:
				worker.switchApplication(ctx, application)
			case application := <-worker.open:
				for {
					worker.openPage = ""
					if application == openTentaclesPage {
						application, worker.openPage = "", "tentacles"
					}
					worker.choosingApplication = application == "\x01"
					if application != "\x01" && !worker.beginEdit(ctx, application) {
						break
					}
					if err := worker.window(ctx); err != nil && ctx.Err() == nil {
						worker.logger.Error("preferences window", "error", err)
					}
					worker.editingActive = false
					worker.choosingApplication = false
					select {
					case application := <-worker.applicationChanges:
						worker.switchApplication(ctx, application)
					default:
					}
					if !worker.openTentaclesAfterClose || ctx.Err() != nil {
						break
					}
					worker.openTentaclesAfterClose = false
					application = openTentaclesPage
				}
			}
		}
	}()
	return nil
}

func (worker *preferencesWorker) Open() {
	select {
	case worker.open <- "":
	default:
	}
}

// openTentaclesPage asks for global preferences opened on the Tentacles page.
const openTentaclesPage = "\x02"

// OpenTentacles opens global preferences on the Tentacles page, or shows
// that page in a window that is already open.
func (worker *preferencesWorker) OpenTentacles() bool {
	select {
	case worker.open <- openTentaclesPage:
		return true
	default:
		return false
	}
}

func (worker *preferencesWorker) OpenApplication() {
	select {
	case worker.open <- "\x00":
	default:
	}
}

func (worker *preferencesWorker) ChooseApplication() {
	select {
	case worker.open <- "\x01":
	default:
	}
}

// Focus handling only publishes the latest foreground application and never
// waits for settings I/O on the native event loop.
func (worker *preferencesWorker) SetApplication(application string) {
	application = strings.TrimSpace(application)
	if application == "" || strings.HasPrefix(strings.ToLower(application), "cthulhu") {
		return
	}
	if worker.live != nil {
		worker.live.requestedApplication.Store(&application)
		worker.live.notifyClipboard()
	}
	select {
	case worker.applicationChanges <- application:
	default:
		select {
		case <-worker.applicationChanges:
		default:
		}
		select {
		case worker.applicationChanges <- application:
		default:
		}
	}
}

func (worker *preferencesWorker) Stop(ctx context.Context) error {
	worker.once.Do(func() {
		if worker.cancel != nil {
			worker.cancel()
		}
	})
	select {
	case <-worker.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
