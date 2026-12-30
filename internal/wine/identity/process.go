// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

// Package identity shares Wine process and prefix identity between discovery
// and AT-SPI foreground correlation without depending on either subsystem.
package identity

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// IsLoader reports whether an executable is a Wine application loader.
func IsLoader(executable string) bool {
	switch strings.ToLower(filepath.Base(executable)) {
	case "wine", "wine64", "wine-preloader", "wine64-preloader":
		return true
	}
	return false
}

// Prefix resolves Wine's prefix from the launching process's environment.
// Missing or relative paths cannot establish a session identity.
func Prefix(environment map[string]string) string {
	path := SandboxPrefix(environment)
	if path == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return path
}

// SandboxPrefix is Prefix for a program whose paths are inside a sandbox.
// Links are left alone: on the host they would lead somewhere else.
func SandboxPrefix(environment map[string]string) string {
	path := environment["WINEPREFIX"]
	if path == "" && environment["STEAM_COMPAT_DATA_PATH"] != "" {
		path = filepath.Join(environment["STEAM_COMPAT_DATA_PATH"], "pfx")
	}
	if path == "" && filepath.IsAbs(environment["HOME"]) {
		path = filepath.Join(environment["HOME"], ".wine")
	}
	if !filepath.IsAbs(path) {
		return ""
	}
	return filepath.Clean(path)
}

// BrowserPublisherMatches ties an explicitly marked publisher to a Wine
// client in the same prefix and user account. The caller must also verify the
// accessible frame's X11 window attribute before granting window ownership.
func BrowserPublisherMatches(procRoot string, publisherPID, clientPID int, uid uint32) bool {
	if publisherPID <= 0 || clientPID <= 0 || publisherPID == clientPID {
		return false
	}
	publisher := filepath.Join(procRoot, strconv.Itoa(publisherPID))
	client := filepath.Join(procRoot, strconv.Itoa(clientPID))
	for _, path := range []string{publisher, client} {
		info, err := os.Stat(path)
		if err != nil {
			return false
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Uid != uid {
			return false
		}
	}
	executable, err := os.Readlink(filepath.Join(client, "exe"))
	if err != nil || !IsLoader(executable) {
		return false
	}
	publisherEnvironment := readEnvironment(publisher)
	if publisherEnvironment["WINE_ACCESS_BROWSER_PUBLISHER"] != "1" {
		return false
	}
	prefix := Prefix(publisherEnvironment)
	return prefix != "" && prefix == Prefix(readEnvironment(client))
}

func readEnvironment(processPath string) map[string]string {
	raw, err := os.ReadFile(filepath.Join(processPath, "environ"))
	if err != nil {
		return nil
	}
	environment := make(map[string]string)
	for _, item := range strings.Split(string(raw), "\x00") {
		if key, value, found := strings.Cut(item, "="); found {
			environment[key] = value
		}
	}
	return environment
}
