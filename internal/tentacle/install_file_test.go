// Copyright (c) 2026 Storm Dragon
// SPDX-License-Identifier: GPL-3.0-or-later
package tentacle

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func writePackageFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(filename, data, 0644); err != nil {
		t.Fatal(err)
	}
	return filename
}

func TestFilePackageInspectsInstallsAndSurvivesRestart(t *testing.T) {
	data := packageArchive(t, nativeMembers(t))
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	for _, name := range []string{"echo-0.1-linux.tar.gz", "echo.tgz"} {
		file, err := InspectPackageFile(context.Background(), writePackageFile(t, name, data))
		if err != nil {
			t.Fatal(name, err)
		}
		if file.SHA256 != digest || file.Manifest.ID != "echo" || file.Manifest.Name != "Echo" || file.Manifest.Version != "0.1" || len(file.Manifest.Capabilities) != 1 || file.Manifest.Capabilities[0] != "presentation" {
			t.Fatal("inspection lost identity, permissions or digest", file)
		}
	}
	filename := writePackageFile(t, "echo.tar.gz", data)
	root := filepath.Join(t.TempDir(), "packages")
	prepared, err := PrepareFilePackage(context.Background(), root, filename, "echo", digest)
	if err != nil {
		t.Fatal(err)
	}
	entry := prepared.Entry
	if !entry.FromFile() || entry.ID != FilePackageID("echo") || entry.LocalID != "echo" || entry.Repository != "" || entry.RepositoryRevision != "" ||
		entry.PackageSHA256 != digest || !entry.Presentation || entry.Interaction || !strings.HasPrefix(entry.Program[0], entry.PackageDirectory+string(filepath.Separator)) {
		t.Fatal("file package entry", entry)
	}
	if FilePackageID("echo") == PackageID(Repository{URL: "https://example.org/team/tentacles", ID: "example.tentacles"}, "echo") {
		t.Fatal("file and repository packages share an ID")
	}
	prepared.Retain()
	registryPath := filepath.Join(filepath.Dir(root), "tentacles.toml")
	registry := &Registry{Path: registryPath}
	if _, err := registry.Load(); err != nil {
		t.Fatal(err)
	}
	if err := registry.Save([]Entry{entry}); err != nil {
		t.Fatal(err)
	}
	loaded, err := (&Registry{Path: registryPath}).Load()
	if err != nil || len(loaded) != 1 || !loaded[0].FromFile() || loaded[0].PackageDirectory != entry.PackageDirectory {
		t.Fatal("file package did not survive a restart", loaded, err)
	}
	if err := RecoverPackages(root, loaded); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(entry.Program[0]); err != nil {
		t.Fatal("recovery removed an installed file package", err)
	}
	if err := RemovePackage(root, entry); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(entry.PackageDirectory); !os.IsNotExist(err) {
		t.Fatal("file package was not removed", err)
	}
}

func TestFilePackageInstallsOnlyTheReviewedBytes(t *testing.T) {
	data := packageArchive(t, nativeMembers(t))
	filename := writePackageFile(t, "echo.tar.gz", data)
	reviewed, err := InspectPackageFile(context.Background(), filename)
	if err != nil {
		t.Fatal(err)
	}
	// The file is replaced after review with a different, valid package.
	members := nativeMembers(t)
	members[0].data = []byte(strings.Replace(packageManifest(), "version='0.1'", "version='0.2'", 1))
	if err := os.WriteFile(filename, packageArchive(t, members), 0644); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "packages")
	if _, err := PrepareFilePackage(context.Background(), root, filename, "echo", reviewed.SHA256); err == nil || !strings.Contains(err.Error(), "changed after it was reviewed") {
		t.Fatal("changed file installed", err)
	}
	if _, err := PrepareFilePackage(context.Background(), root, filename, "other", fmt.Sprintf("%x", sha256.Sum256(packageArchive(t, members)))); err == nil {
		t.Fatal("package installed under another reviewed ID")
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 0 {
		t.Fatal("refused install left files behind", files, err)
	}
}

func TestFilePackageRejectsUnsafeFilesAndArchives(t *testing.T) {
	data := packageArchive(t, nativeMembers(t))
	directory := t.TempDir()
	fifo := filepath.Join(directory, "pipe.tar.gz")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(directory, "folder.tgz")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	link := writePackageFile(t, "link.tar.gz", packageArchive(t, append(nativeMembers(t), archiveMember{name: "escape", kind: tar.TypeSymlink})))
	manifest := strings.Replace(packageManifest(), "name='Echo'", "name='Echo\x07'", 1)
	badName := writePackageFile(t, "bad.tar.gz", packageArchive(t, append([]archiveMember{{name: "tentacle.toml", data: []byte(manifest), mode: 0644}}, nativeMembers(t)[1])))
	for _, filename := range []string{
		"echo.tar.gz", // relative
		writePackageFile(t, "echo.zip", data),
		fifo, folder, link, badName,
		writePackageFile(t, "plain.tar.gz", []byte("not a package")),
		filepath.Join(directory, "missing.tar.gz"),
	} {
		if _, err := InspectPackageFile(context.Background(), filename); err == nil {
			t.Fatal("unsafe package file accepted", filename)
		}
	}
	if _, err := PrepareFilePackage(context.Background(), filepath.Join(t.TempDir(), "packages"), writePackageFile(t, "echo.tar.gz", data), "echo", "not-a-digest"); err == nil {
		t.Fatal("request without a reviewed digest accepted")
	}
}

func TestFilePackageEntryValidation(t *testing.T) {
	data := packageArchive(t, nativeMembers(t))
	prepared, err := PrepareFilePackage(context.Background(), filepath.Join(t.TempDir(), "packages"), writePackageFile(t, "echo.tar.gz", data), "echo", fmt.Sprintf("%x", sha256.Sum256(data)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = prepared.Discard() }()
	for name, change := range map[string]func(*Entry){
		"repository ID":       func(entry *Entry) { entry.RepositoryID = "example.tentacles" },
		"repository revision": func(entry *Entry) { entry.RepositoryRevision = strings.Repeat("a", 40) },
		"missing local ID":    func(entry *Entry) { entry.LocalID = "" },
		"foreign package ID":  func(entry *Entry) { entry.ID = FilePackageID("other") },
		"missing digest":      func(entry *Entry) { entry.PackageSHA256 = "" },
	} {
		entry := prepared.Entry
		change(&entry)
		if ValidateEntries([]Entry{entry}) == nil {
			t.Fatal("invalid file package entry accepted:", name)
		}
	}
}
