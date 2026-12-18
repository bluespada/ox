package config

import (
	"path/filepath"
	"testing"
	"time"
)

func TestShouldEmitSnapshotWhenWatchedSettingsChange(t *testing.T) {
	dir := t.TempDir()
	paths := LayerPaths{
		GlobalSettings: filepath.Join(dir, "settings.json"),
		GlobalModels:   filepath.Join(dir, "models.json"),
	}
	w, err := NewWatcher(paths)
	if err != nil {
		t.Fatalf("NewWatcher error: %v", err)
	}
	defer func() { _ = w.Close() }()
	writeFile(t, paths.GlobalSettings, `{"defaultModel":"acme/fast"}`)

	select {
	case snapshot := <-w.Events():
		if snapshot.Settings.DefaultModel != "acme/fast" {
			t.Errorf("DefaultModel = %q, want acme/fast", snapshot.Settings.DefaultModel)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for settings snapshot")
	}
}

func TestShouldReportErrorWhenWatchedSettingsBecomeInvalid(t *testing.T) {
	dir := t.TempDir()
	paths := LayerPaths{
		GlobalSettings: filepath.Join(dir, "settings.json"),
		GlobalModels:   filepath.Join(dir, "models.json"),
	}
	w, err := NewWatcher(paths)
	if err != nil {
		t.Fatalf("NewWatcher error: %v", err)
	}
	defer func() { _ = w.Close() }()
	writeFile(t, paths.GlobalSettings, `{"defaultModel":`)

	select {
	case err := <-w.Errors():
		if err == nil {
			t.Fatal("Errors delivered nil, want parse error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for reload error")
	}
}
