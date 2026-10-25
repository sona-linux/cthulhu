package config

import (
	"path/filepath"
	"testing"
)

func TestClipboardReadingDefaultsOffForExistingSettings(t *testing.T) {
	settings, err := Load(filepath.Join("testdata", "settings-v2.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if settings.Reading.AutomaticallyReadClipboardChanges {
		t.Fatal("omitted clipboard reading preference defaults on")
	}
}
