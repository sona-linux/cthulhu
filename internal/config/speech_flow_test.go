package config

import (
	"path/filepath"
	"testing"
)

func TestSpeechFlowDefaultsPersistenceAndApplicationOverride(t *testing.T) {
	settings := DefaultSettings()
	if settings.Reading.SpeakRoleBeforeContent || !settings.Reading.EnablePauseBreaks {
		t.Fatal("default speech flow changed")
	}
	omitted, err := Load(writeConfig(t, "schema-version = 2\nactive-profile = 'default'\n[profiles.default]\n"))
	if err != nil || omitted.Reading.SpeakRoleBeforeContent || !omitted.Reading.EnablePauseBreaks {
		t.Fatalf("old profile speech flow = %+v, %v", omitted.Reading, err)
	}
	store, err := NewStore(filepath.Join(t.TempDir(), "settings.toml"))
	if err != nil {
		t.Fatal(err)
	}
	settings.Reading.SpeakRoleBeforeContent = true
	settings.Reading.EnablePauseBreaks = false
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load()
	if err != nil || !loaded.Reading.SpeakRoleBeforeContent || loaded.Reading.EnablePauseBreaks {
		t.Fatalf("saved speech flow = %+v, %v", loaded.Reading, err)
	}
	inherited, _, err := store.LoadForApplication("Editor")
	if err != nil || !inherited.Reading.SpeakRoleBeforeContent || inherited.Reading.EnablePauseBreaks {
		t.Fatalf("inherited speech flow = %+v, %v", inherited.Reading, err)
	}
	loaded.Reading.SpeakRoleBeforeContent = false
	loaded.Reading.EnablePauseBreaks = true
	if err := store.SaveForApplication("Editor", loaded); err != nil {
		t.Fatal(err)
	}
	overridden, found, err := store.LoadForApplication("Editor")
	if err != nil || !found || overridden.Reading.SpeakRoleBeforeContent || !overridden.Reading.EnablePauseBreaks {
		t.Fatalf("application speech flow = %+v, %t, %v", overridden.Reading, found, err)
	}
	global, err := store.Load()
	if err != nil || !global.Reading.SpeakRoleBeforeContent || global.Reading.EnablePauseBreaks {
		t.Fatalf("application override changed global = %+v, %v", global.Reading, err)
	}
}
