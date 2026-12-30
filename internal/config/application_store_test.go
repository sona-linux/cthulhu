package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplicationSettingsPersistWithoutChangingGlobalProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.toml")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	global := DefaultSettings()
	global.TimeFormat = "24-hour"
	if err := store.Save(global); err != nil {
		t.Fatal(err)
	}
	application := global
	application.TimeFormat = "12-hour"
	if err := store.SaveForApplication("Example Editor", application); err != nil {
		t.Fatal(err)
	}
	other := global
	other.DateFormat = "numbers-ymd"
	if err := store.SaveForApplication("Other Editor", other); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := reopened.Load()
	if err != nil || loaded.TimeFormat != "24-hour" || loaded.ActiveProfile != "default" {
		t.Fatalf("global = %+v, %v", loaded, err)
	}
	appLoaded, found, err := reopened.LoadForApplication("Example Editor")
	if err != nil || !found || appLoaded.TimeFormat != "12-hour" {
		t.Fatalf("application = %+v, found %t, %v", appLoaded, found, err)
	}
	missing, found, err := reopened.LoadForApplication("Unknown Editor")
	if err != nil || found || missing.TimeFormat != "24-hour" {
		t.Fatalf("unmapped = %+v, found %t, %v", missing, found, err)
	}
	global.DateFormat = "numbers-mdy"
	if err := reopened.Save(global); err != nil {
		t.Fatal(err)
	}
	appLoaded, found, err = reopened.LoadForApplication("Example Editor")
	if err != nil || !found || appLoaded.TimeFormat != "12-hour" || appLoaded.DateFormat != "numbers-mdy" {
		t.Fatalf("application after global save = %+v, found %t, %v", appLoaded, found, err)
	}
}

func TestOnlyApplicationProfilesCanBeIgnored(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.toml")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if ignored, err := store.IgnoredApplications(); err != nil || len(ignored) != 0 {
		t.Fatalf("missing file: ignored %v, error %v", ignored, err)
	}
	settings := DefaultSettings()
	settings.IgnoreApplication = true
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveForApplication("Example Game", settings); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveForApplication("Example Editor", DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	global, err := store.Load()
	if err != nil || global.IgnoreApplication {
		t.Fatalf("global ignore = %v, error %v", global.IgnoreApplication, err)
	}
	for application, want := range map[string]bool{"Example Game": true, "Example Editor": false, "Unsaved": false} {
		loaded, _, err := store.LoadForApplication(application)
		if err != nil || loaded.IgnoreApplication != want {
			t.Errorf("%s: ignore = %v, error %v", application, loaded.IgnoreApplication, err)
		}
	}
	if ignored, err := store.IgnoredApplications(); err != nil || len(ignored) != 1 || ignored[0] != "Example Game" {
		t.Fatalf("ignored %v, error %v", ignored, err)
	}
	// A hand-edited global profile must not silence the whole reader.
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(contents), "[profiles.default]\n", "[profiles.default]\nignore = true\n", 1)
	if edited == string(contents) {
		t.Fatal("fixture did not find the global profile")
	}
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if global, err = store.Load(); err != nil || global.IgnoreApplication {
		t.Fatalf("edited global ignore = %v, error %v", global.IgnoreApplication, err)
	}
}
