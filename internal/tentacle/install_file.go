// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later

package tentacle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// PackageFile is a release archive the user chose from disk, checked the same
// way as a downloaded package. SHA256 binds the review to the bytes that the
// later installation must contain.
type PackageFile struct {
	Manifest Manifest
	SHA256   string
}

// FilePackageID names a package installed from a file. Repository package IDs
// always hash an HTTPS origin, so the two can never collide.
func FilePackageID(localID string) string {
	return PackageID(Repository{}, localID)
}

// FromFile reports whether the entry is a package installed from a file, as
// opposed to a repository package or an explicitly added local program.
func (entry Entry) FromFile() bool {
	return entry.Repository == "" && entry.PackageDirectory != ""
}

// PackageFileName accepts the gzip tar names that release tooling produces.
func PackageFileName(filename string) bool {
	name := strings.ToLower(filepath.Base(filename))
	return strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".tgz")
}

// InspectPackageFile unpacks a private copy of the file into a temporary
// directory, checks it, and removes it again. The manifest and digest come
// from the same copy, so a file replaced during inspection cannot pair one
// package's permissions with another package's digest.
func InspectPackageFile(ctx context.Context, filename string) (PackageFile, error) {
	directory, err := os.MkdirTemp("", "cthulhu-package-")
	if err != nil {
		return PackageFile{}, err
	}
	defer func() { _ = os.RemoveAll(directory) }()
	archive, digest, err := copyPackageFile(filename, directory)
	if err != nil {
		return PackageFile{}, err
	}
	defer archive.Close()
	stage := filepath.Join(directory, "stage")
	if err := os.Mkdir(stage, 0700); err != nil {
		return PackageFile{}, err
	}
	contents, err := unpackPackage(ctx, archive, stage)
	if err != nil {
		return PackageFile{}, err
	}
	if err := validateFileManifest(contents.manifest); err != nil {
		return PackageFile{}, err
	}
	return PackageFile{Manifest: contents.manifest, SHA256: digest}, nil
}

// PrepareFilePackage installs the reviewed file. It copies the file into the
// managed root while hashing it and refuses it unless the digest matches the
// one the user reviewed, so a file changed after review installs nothing.
func PrepareFilePackage(ctx context.Context, root, filename, localID, digest string) (_ *PreparedPackage, resultError error) {
	if !metadataId(localID) || !validDigest(digest) {
		return nil, errors.New("Invalid package file request.")
	}
	prepared, stage, err := newPackageStage(root)
	if err != nil {
		return nil, err
	}
	defer func() {
		if resultError != nil {
			_ = prepared.Discard()
		}
	}()
	archive, copied, err := copyPackageFile(filename, root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(archive.Name()) }()
	defer archive.Close()
	if copied != digest {
		return nil, errors.New("The package file changed after it was reviewed; nothing was installed. Choose the file again.")
	}
	contents, err := unpackPackage(ctx, archive, stage)
	if err != nil {
		return nil, err
	}
	manifest := contents.manifest
	if err := validateFileManifest(manifest); err != nil {
		return nil, err
	}
	if manifest.ID != localID {
		return nil, errors.New("The package file changed after it was reviewed; nothing was installed. Choose the file again.")
	}
	identity := Entry{ID: FilePackageID(localID), LocalID: localID, Name: manifest.Name, Version: manifest.Version, PackageSHA256: digest}
	if err := publishPackage(ctx, prepared, root, stage, contents, identity); err != nil {
		return nil, err
	}
	return prepared, nil
}

// copyPackageFile copies a bounded regular file into a new private file in
// directory and returns it rewound, with its SHA-256.
func copyPackageFile(filename, directory string) (*os.File, string, error) {
	if !filepath.IsAbs(filename) || filepath.Clean(filename) != filename {
		return nil, "", errors.New("Choose the package file by its full path.")
	}
	if !PackageFileName(filename) {
		return nil, "", errors.New("Choose a Tentacle package ending in .tar.gz or .tgz.")
	}
	// Nonblocking open keeps a FIFO from stalling the caller before the
	// regular-file check below.
	source, err := os.OpenFile(filename, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, "", fmt.Errorf("The package file could not be opened: %w", err)
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, "", errors.New("The package must be a regular file.")
	}
	if info.Size() > maxPackageBytes {
		return nil, "", ErrLimit
	}
	// Downloads use the same name, so startup recovery removes a copy left by
	// a crash.
	archive, err := os.CreateTemp(directory, ".download-")
	if err != nil {
		return nil, "", err
	}
	cleanup := func() {
		_ = archive.Close()
		_ = os.Remove(archive.Name())
	}
	digest := sha256.New()
	count, err := io.Copy(io.MultiWriter(archive, digest), io.LimitReader(source, maxPackageBytes+1))
	if err != nil {
		cleanup()
		return nil, "", errors.New("The package file could not be read.")
	}
	if count > maxPackageBytes {
		cleanup()
		return nil, "", ErrLimit
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return nil, "", err
	}
	return archive, hex.EncodeToString(digest.Sum(nil)), nil
}

// validateFileManifest applies the catalog's metadata rules to a package that
// has no catalog entry to compare against.
func validateFileManifest(manifest Manifest) error {
	if err := validateConflicts(manifest.ID, manifest.Conflicts); err != nil {
		return err
	}
	if manifest.FormatVersion != 1 || !metadataId(manifest.ID) || !metadataText(manifest.Name, true) || !metadataText(manifest.Description, false) || !metadataText(manifest.Version, true) || len(manifest.Releases) != 0 {
		return errors.New("Package manifest has invalid identity or display metadata.")
	}
	if len(manifest.Capabilities) > 16 {
		return ErrLimit
	}
	seen := make(map[string]bool)
	for _, capability := range manifest.Capabilities {
		if !metadataId(capability) || seen[capability] {
			return errors.New("Package manifest has invalid or duplicate capabilities.")
		}
		seen[capability] = true
	}
	return nil
}
