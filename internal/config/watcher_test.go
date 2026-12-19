package config

import (
	"path/filepath"
	"testing"

	"github.com/fsnotify/fsnotify"
)

type fakeSource struct {
	events chan fsnotify.Event
	errs   chan error
}

func newFakeSource() *fakeSource {
	return &fakeSource{
		events: make(chan fsnotify.Event, 4),
		errs:   make(chan error, 4),
	}
}

func (f *fakeSource) Add(string) error              { return nil }
func (f *fakeSource) Close() error                  { return nil }
func (f *fakeSource) Events() <-chan fsnotify.Event { return f.events }
func (f *fakeSource) Errors() <-chan error          { return f.errs }

func TestShouldEmitSnapshotWhenWatchedSettingsChange(t *testing.T) {
	dir := t.TempDir()
	paths := LayerPaths{
		GlobalSettings: filepath.Join(dir, "settings.json"),
		GlobalModels:   filepath.Join(dir, "models.json"),
	}
	source := newFakeSource()
	w, err := newWatcher(paths, source)
	if err != nil {
		t.Fatalf("newWatcher error: %v", err)
	}
	defer func() { _ = w.Close() }()
	writeFile(t, paths.GlobalSettings, `{"defaultModel":"acme/fast"}`)
	source.events <- fsnotify.Event{Name: paths.GlobalSettings, Op: fsnotify.Write}

	snapshot := <-w.Events()
	if snapshot.Settings.DefaultModel != "acme/fast" {
		t.Errorf("DefaultModel = %q, want acme/fast", snapshot.Settings.DefaultModel)
	}
}

func TestShouldReportErrorWhenWatchedSettingsBecomeInvalid(t *testing.T) {
	dir := t.TempDir()
	paths := LayerPaths{
		GlobalSettings: filepath.Join(dir, "settings.json"),
		GlobalModels:   filepath.Join(dir, "models.json"),
	}
	source := newFakeSource()
	w, err := newWatcher(paths, source)
	if err != nil {
		t.Fatalf("newWatcher error: %v", err)
	}
	defer func() { _ = w.Close() }()
	writeFile(t, paths.GlobalSettings, `{"defaultModel":`)
	source.events <- fsnotify.Event{Name: paths.GlobalSettings, Op: fsnotify.Write}

	if err := <-w.Errors(); err == nil {
		t.Fatal("Errors delivered nil, want parse error")
	}
}
