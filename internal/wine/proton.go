// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package wine

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func program_name(commandLine string) string {
	name := strings.SplitN(commandLine, "\x00", 2)[0]
	return filepath.Base(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), "\\", "/"))
}

func wine_loader(exe, configured string) string {
	if executable(configured) {
		// Protontricks' proxy requires its own runtime environment. Join the
		// existing server with the actual Proton loader instead.
		file, err := os.Open(configured)
		if err == nil {
			data := make([]byte, 8192)
			count, _ := file.Read(data)
			file.Close()
			if !bytes.Contains(data[:count], []byte("PROTONTRICKS_STEAM_RUNTIME")) {
				return configured
			}
		}
	}
	directory := filepath.Dir(exe)
	for _, name := range []string{strings.TrimSuffix(filepath.Base(exe), "-preloader"), "wine"} {
		candidate := filepath.Join(directory, name)
		if executable(candidate) {
			return candidate
		}
	}
	for range 5 {
		parent := filepath.Dir(directory)
		if parent == directory || parent == string(filepath.Separator) {
			break
		}
		directory = parent
		for _, name := range []string{"wine", "wine64"} {
			candidate := filepath.Join(directory, "bin", name)
			if executable(candidate) {
				return candidate
			}
		}
	}
	return ""
}

func (manager *Manager) controller_only(source prefix) bool {
	if manager.ControllerOnly || os.Getenv("WINE_ACCESS_NO_DIALOG_READER") != "" && os.Getenv("WINE_ACCESS_NO_DIALOG_READER") != "0" {
		return true
	}
	for _, name := range manager.ExcludedPrograms {
		if source.programs[strings.ToLower(name)] {
			return true
		}
	}
	return false
}

func (manager *Manager) helper_arguments(controllerOnly bool) []string {
	var arguments []string
	names := append([]string(nil), manager.ExcludedPrograms...)
	sort.Strings(names)
	for _, name := range names {
		// Validate again at the process boundary; never pass paths or separators
		// into the native hook exclusion list.
		if name != "" && !strings.ContainsAny(name, "\x00\r\n/\\") {
			arguments = append(arguments, "--exclude-hook-program", strings.ToLower(name))
		}
	}
	if controllerOnly {
		arguments = append(arguments, "--no-dialog-reader")
	}
	return arguments
}
