// Cthulhu screen reader.
// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version.
//
// This program is distributed in the hope that it will be useful, but WITHOUT
// ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or
// FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for
// more details.
//
// You should have received a copy of the GNU General Public License along with
// this program. If not, see <https://www.gnu.org/licenses/gpl-3.0.html>.

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"syscall"
	"time"

	"git.stormux.org/storm/cthulhu/internal/app"
	"git.stormux.org/storm/cthulhu/internal/atspi"
	"git.stormux.org/storm/cthulhu/internal/clipboard"
	"git.stormux.org/storm/cthulhu/internal/config"
	"git.stormux.org/storm/cthulhu/internal/i18n"
	"git.stormux.org/storm/cthulhu/internal/logging"
	"git.stormux.org/storm/cthulhu/internal/notificationui"
	"git.stormux.org/storm/cthulhu/internal/ocrcapture"
	"git.stormux.org/storm/cthulhu/internal/ocrconfirm"
	"git.stormux.org/storm/cthulhu/internal/preferences"
	"git.stormux.org/storm/cthulhu/internal/shortcutui"
	"git.stormux.org/storm/cthulhu/internal/speechhistoryui"
	"git.stormux.org/storm/cthulhu/internal/tentacle"
	"git.stormux.org/storm/cthulhu/internal/version"
	"git.stormux.org/storm/cthulhu/internal/wine"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "cthulhu: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, arguments []string, stdout, stderr io.Writer) (result error) {
	i18n.Use(i18n.New(i18n.LocaleDir, i18n.Language()))
	options := flag.NewFlagSet("cthulhu", flag.ContinueOnError)
	options.SetOutput(stderr)
	tentacleFile := options.String("tentacles", "", "explicit local tentacle launch list (experimental JSON)")
	tentacleParent := options.String("tentacle-cgroup-parent", "auto", "optional delegated cgroup v2 parent; auto uses CTHULHU_TENTACLE_CGROUP_PARENT or process supervision")
	noTentacles := options.Bool("no-tentacles", false, "start without tentacles, ignoring saved tentacles and the local launch list")
	tentacleGuardian := options.Bool("tentacle-guardian", false, "run the internal tentacle lifetime helper")
	showVersion := options.Bool("version", false, "print version and exit")
	shortVersion := options.Bool("v", false, "print version and exit")
	replace := options.Bool("replace", false, "stop the running Cthulhu instance before starting")
	shortReplace := options.Bool("r", false, "stop the running Cthulhu instance before starting")
	checkConfig := options.Bool("check-config", false, "validate configuration and exit")
	greeterStdin := options.Bool("greeter-settings-stdin", false, "receive an internal greeter settings snapshot")
	greeter := options.String("greeter", "", "copy the saved active profile to a greeter account and exit (supported: lightdm)")
	shortSettings := options.Bool("s", false, "open the preferences window at startup")
	settingsFlag := options.Bool("settings", false, "open the preferences window at startup")
	laptopLayout := options.Bool("l", false, "start with laptop layout and Caps Lock as the Cthulhu key for this session")
	preferencesUI := options.Bool("preferences-ui", false, "run the internal preferences helper (private pipe protocol)")
	notificationListUI := options.Bool("notification-list-ui", false, "run the internal notification list helper (private pipe protocol)")
	speechHistoryUI := options.Bool("speech-history-ui", false, "run the internal speech history helper (private pipe protocol)")
	shortcutListUI := options.Bool("shortcut-list-ui", false, "run the internal shortcut list helper (private pipe protocol)")
	clipboardRead := options.Bool("clipboard-read", false, "run the internal clipboard reader (private pipe protocol)")
	clipboardWatch := options.Bool("clipboard-watch", false, "run the internal clipboard change helper (private pipe protocol)")
	ocrCapture := options.Bool("ocr-capture", false, "run the internal OCR capture helper (private pipe protocol)")
	ocrConfirm := options.Bool("ocr-confirm", false, "run the internal OCR click confirmation helper")
	appendLog := options.Bool("append", false, "preserve existing debug log contents (requires --debug-file or --debug-db)")
	debugFile := options.String("debug-file", "", "enable debug logging only to this file, replacing existing contents")
	debugDB := options.String("debug-db", "", "enable debug logging only to this DuckDB database, replacing existing contents")
	speechSocket := options.String(
		"speech-socket",
		"",
		"Speech Dispatcher SSIP socket (overrides SPEECHD_ADDRESS and SPEECHD_SOCKET)",
	)
	configPath := options.String(
		"config",
		"",
		"TOML configuration file (default: $XDG_DATA_HOME/cthulhu/user-settings-go.toml)",
	)
	options.Usage = func() {
		fmt.Fprintln(stdout, version.Details(
			atspi.Version(),
			os.Getenv("XDG_SESSION_TYPE"),
			os.Getenv("XDG_SESSION_DESKTOP"),
			wine.InstalledVersion(),
		))
		fmt.Fprintln(stdout)
		fmt.Fprintln(stdout, "Usage: cthulhu [options]")
		fmt.Fprintln(stdout)
		fmt.Fprintln(stdout, "Options:")
		// Helpers remain parseable but are not part of the public help.
		visibleOptions := flag.NewFlagSet("cthulhu", flag.ContinueOnError)
		visibleOptions.SetOutput(stderr)
		options.VisitAll(func(option *flag.Flag) {
			switch option.Name {
			case "preferences-ui", "notification-list-ui", "speech-history-ui", "shortcut-list-ui",
				"clipboard-read", "clipboard-watch", "ocr-capture", "ocr-confirm", "tentacle-guardian", "greeter-settings-stdin":
				return
			}
			visibleOptions.Var(option.Value, option.Name, option.Usage)
			visibleOptions.Lookup(option.Name).DefValue = option.DefValue
		})
		visibleOptions.PrintDefaults()
	}

	if err := options.Parse(arguments); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return fmt.Errorf("parse command line: %w", err)
	}
	if options.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", options.Arg(0))
	}
	if *appendLog && *debugFile == "" && *debugDB == "" {
		return errors.New("--append requires --debug-file or --debug-db")
	}
	if *debugFile != "" && *debugDB != "" && sameDestination(*debugFile, *debugDB) {
		return errors.New("--debug-file and --debug-db must be different files")
	}
	if *showVersion || *shortVersion {
		fmt.Fprintln(stdout, version.Details(
			atspi.Version(),
			os.Getenv("XDG_SESSION_TYPE"),
			os.Getenv("XDG_SESSION_DESKTOP"),
			wine.InstalledVersion(),
		))
		return nil
	}
	if *preferencesUI {
		return preferences.Run(ctx, os.Stdin, stdout)
	}
	if *tentacleGuardian {
		return tentacle.RunSupervisor(ctx)
	}
	if *ocrConfirm {
		return ocrconfirm.Run(os.Stdin, stdout)
	}
	if *notificationListUI {
		return notificationui.Run(ctx, os.Stdin, stdout)
	}
	if *shortcutListUI {
		return shortcutui.Run(os.Stdin)
	}
	if *speechHistoryUI {
		return speechhistoryui.Run(ctx, os.Stdin, stdout)
	}
	if *clipboardRead {
		return clipboard.WriteMessage(stdout)
	}
	if *clipboardWatch {
		return clipboard.WatchText(ctx, os.Stdin, stdout)
	}
	if *ocrCapture {
		return ocrcapture.Run(ctx, os.Stdin, stdout)
	}
	var greeterAccount *user.User
	if *greeterStdin && (*greeter == "" || *configPath != "") {
		return errors.New("--greeter-settings-stdin requires --greeter and cannot be combined with --config")
	}
	if *greeter != "" {
		var err error
		greeterAccount, err = lookupGreeterAccount(*greeter)
		if err != nil {
			return err
		}
		if os.Geteuid() == 0 && *configPath == "" {
			return errors.New("run --greeter as your normal user; it requests sudo authentication when needed (root must supply --config FILE)")
		}
	}
	logger := slog.New(slog.DiscardHandler)
	if *debugFile != "" || *debugDB != "" {
		// Open the database first: its routine failure modes (libduckdb not
		// installed, foreign file) must not destroy an existing debug log
		// by truncating it before the run even starts.
		var databaseWriter, fileWriter logging.DiagnosticsWriter
		if *debugDB != "" {
			var err error
			databaseWriter, err = logging.OpenDuckDB(*debugDB, *appendLog, os.Getpid())
			if err != nil {
				return fmt.Errorf("open debug database: %w", err)
			}
		}
		if *debugFile != "" {
			var err error
			fileWriter, err = logging.OpenFile(*debugFile, nil, *appendLog)
			if err != nil {
				if databaseWriter != nil {
					_ = databaseWriter.Close()
				}
				return fmt.Errorf("open debug log: %w", err)
			}
		}
		sinks := make([]logging.DiagnosticsWriter, 0, 2)
		if fileWriter != nil {
			sinks = append(sinks, fileWriter)
		}
		if databaseWriter != nil {
			sinks = append(sinks, databaseWriter)
		}
		diagnostics := logging.NewAsync(logging.NewMultiWriter(sinks...), logging.AsyncOptions{
			Options: logging.Options{Level: slog.LevelDebug, AddSource: true},
		})
		defer func() {
			stopContext, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := diagnostics.Stop(stopContext); err != nil {
				result = errors.Join(result, fmt.Errorf("stop diagnostics: %w", err))
			}
		}()
		logger = diagnostics.Logger()
	}
	logger.Info("starting Cthulhu", "version", version.String(), "pid", os.Getpid(),
		"build", version.RuntimeIdentity(), "atspi_version", atspi.Version(),
		"session_type", os.Getenv("XDG_SESSION_TYPE"), "session_desktop", os.Getenv("XDG_SESSION_DESKTOP"),
		"x11_display_available", os.Getenv("DISPLAY") != "", "wayland_display_available", os.Getenv("WAYLAND_DISPLAY") != "")
	var settings config.Settings
	var err error
	if *greeterStdin {
		settings, err = config.ReadGreeterSettings(os.Stdin)
	} else {
		settings, err = config.Load(*configPath)
	}
	if err != nil {
		logger.Error("load configuration", "error", err)
		return err
	}
	if *checkConfig {
		if settings.Loaded && settings.ActiveProfile != "" {
			fmt.Fprintf(stdout, "Configuration is valid; active profile: %s.\n", settings.ActiveProfile)
		} else if settings.Loaded {
			fmt.Fprintln(stdout, "Configuration is valid.")
		} else {
			fmt.Fprintln(stdout, "Configuration file not found; built-in defaults are valid.")
		}
		return nil
	}
	if greeterAccount != nil {
		return copyGreeterSettings(ctx, settings, greeterAccount, stdout, stderr)
	}
	if *replace || *shortReplace {
		if err := replaceRunning(ctx); err != nil {
			return fmt.Errorf("replace running Cthulhu: %w", err)
		}
	}

	if settings.Loaded {
		logger.Info("loaded configuration", "profile", settings.ActiveProfile,
			"keyboard_layout", settings.KeyboardLayout, "cthulhu_modifier_keys", settings.CthulhuModifierKeys)
	} else {
		logger.Info("configuration not found; using defaults")
	}
	registryPath := tentacle.RegistryPath(settings.Path)
	if *noTentacles {
		*tentacleFile = ""
		registryPath = ""
	}
	err = app.Run(ctx, app.Options{
		TentacleFile:         *tentacleFile,
		TentacleRegistry:     registryPath,
		TentacleCgroupParent: *tentacleParent,
		EnableRemote:         true,
		OpenPreferences:      *shortSettings || *settingsFlag,
		LaptopLayout:         *laptopLayout,
		Logger:               logger,
		SpeechSocket:         *speechSocket,
		Settings:             &settings,
	})
	if err != nil {
		logger.Error("Cthulhu stopped with an error", "error", err)
	} else {
		logger.Info("Cthulhu stopped")
	}
	return err
}

// resolvedDestination returns the cleaned absolute path with the parent
// directory (and a final symlink, even a dangling one) resolved, so aliases
// compare equal even when the target does not exist yet. Resolution errors
// fall back to the cleaned absolute path.
func resolvedDestination(path string, depth int) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	directory, err := filepath.EvalSymlinks(filepath.Dir(absolute))
	if err != nil {
		return absolute
	}
	resolved := filepath.Join(directory, filepath.Base(absolute))
	if depth < 40 {
		if info, err := os.Lstat(resolved); err == nil && info.Mode()&os.ModeSymlink != 0 {
			if target, err := os.Readlink(resolved); err == nil {
				if !filepath.IsAbs(target) {
					target = filepath.Join(directory, target)
				}
				return resolvedDestination(target, depth+1)
			}
		}
	}
	return resolved
}

// sameDestination reports whether two sink paths name the same file, via
// resolved absolute paths or, when both exist, file identity (symlink and
// ./ aliases). Sharing one file between the NDJSON and DuckDB sinks would
// corrupt both.
func sameDestination(a, b string) bool {
	if resolvedDestination(a, 0) == resolvedDestination(b, 0) {
		return true
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}
