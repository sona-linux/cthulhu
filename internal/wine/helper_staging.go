// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package wine

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// A helperSet is a launch-local snapshot of the complete installed helper.
// Publishing and verification use the same bytes and modes that form its digest.
type helperSet struct {
	files  []helperFile
	digest string
}

type helperFile struct {
	name string
	data []byte
	mode os.FileMode
}

// A pressure-vessel wineserver cannot see the host's /usr. Publish complete,
// immutable helper sets in the home-mounted state directory. Never overwrite
// an older set: running processes may still have its sidecar mapped.
func stageHelper(helper string, environment map[string]string) (string, error) {
	if _, present := environment["PRESSURE_VESSEL_RUNTIME"]; !present {
		return helper, nil
	}
	stateHome := os.Getenv("XDG_STATE_HOME")
	if stateHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		stateHome = filepath.Join(home, ".local", "state")
	}
	if !filepath.IsAbs(stateHome) {
		return "", fmt.Errorf("Wine helper state directory must be absolute")
	}
	set, err := readHelperSet(helper)
	if err != nil {
		return "", err
	}
	stage, err := set.publish(filepath.Join(stateHome, "cthulhu", "wine-access", "helper"))
	if err != nil {
		return "", err
	}
	return filepath.Join(stage, filepath.Base(helper)), nil
}

// optionalHelperFiles are staged when installed. Older wine-access builds
// lack the SAPI voice engines; their helper then reports the voice unavailable.
// Builds without the publisher and its workers keep every window on the
// announcement path, and builds without the UI Automation reader leave
// programs that offer nothing else unread. The helper runs on the host and
// starts the native publisher from its own directory, so the publisher must be
// staged with it.
var optionalHelperFiles = map[string]bool{
	"wine-access-sapi.dll":           true,
	"wine-access-sapi32.dll":         true,
	"wine-access-browser-publisher":  true,
	"wine-access-browser-worker.exe": true,
	"wine-access-window-worker.exe":  true,
	"wine-access-uia.dll":            true,
	"wine-access-uia32.dll":          true,
}

func readHelperSet(helper string) (*helperSet, error) {
	names := []string{filepath.Base(helper), filepath.Base(helper) + ".so", "wine-access-menu.dll", "wine-access-menu32.dll", "wine-access-menu-host32.exe", "wine-access-sapi.dll", "wine-access-sapi32.dll", "wine-access-browser-publisher", "wine-access-browser-worker.exe", "wine-access-window-worker.exe", "wine-access-uia.dll", "wine-access-uia32.dll"}
	set := &helperSet{}
	digest := sha256.New()
	for _, name := range names {
		path := filepath.Join(filepath.Dir(helper), name)
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) && optionalHelperFiles[name] {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read helper set: %w", err)
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		file := helperFile{name: name, data: data, mode: 0600}
		if info.Mode().Perm()&0111 != 0 {
			file.mode = 0700
		}
		fmt.Fprintf(digest, "%s\x00%d\x00%d\x00", name, len(data), file.mode)
		digest.Write(data)
		set.files = append(set.files, file)
	}
	set.digest = fmt.Sprintf("%x", digest.Sum(nil))
	return set, nil
}

func (set *helperSet) publish(root string) (string, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	// A damaged or tampered set is never overwritten in place: a running
	// process may still have its sidecar mapped. Repair by publishing the
	// same verified bytes under the next suffixed directory; later launches
	// scan the same sequence and reuse the first set that verifies.
	for attempt := range 128 {
		name := set.digest
		if attempt > 0 {
			name = fmt.Sprintf("%s-repair-%d", set.digest, attempt)
		}
		stage := filepath.Join(root, name)
		if _, err := os.Stat(stage); err == nil {
			if err := set.verify(stage); err == nil {
				return stage, nil
			}
			continue
		} else if !os.IsNotExist(err) {
			return "", err
		}
		temporary, err := os.MkdirTemp(root, ".stage-")
		if err != nil {
			return "", err
		}
		for _, file := range set.files {
			if err := os.WriteFile(filepath.Join(temporary, file.name), file.data, file.mode); err != nil {
				_ = os.RemoveAll(temporary)
				return "", err
			}
		}
		if err := os.Rename(temporary, stage); err != nil {
			_ = os.RemoveAll(temporary)
			if info, statErr := os.Stat(stage); statErr != nil || !info.IsDir() {
				return "", err
			}
			// Another publisher won the race; re-evaluate its set.
			continue
		}
		if err := set.verify(stage); err != nil {
			continue
		}
		return stage, nil
	}
	return "", fmt.Errorf("no intact staged Wine helper set could be published")
}

func (set *helperSet) verify(stage string) error {
	for _, file := range set.files {
		path := filepath.Join(stage, file.name)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(data, file.data) || info.Mode().Perm() != file.mode {
			return fmt.Errorf("incomplete or modified staged Wine helper")
		}
	}
	return nil
}
