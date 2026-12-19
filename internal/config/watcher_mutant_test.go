package config

import (
	"path/filepath"
	"testing"

	"github.com/fsnotify/fsnotify"
)

func TestShouldKeepWatchingWhenReloadFails(t *testing.T) {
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

	writeFile(t, paths.GlobalSettings, `{"defaultModel":"acme/recovered"}`)
	source.events <- fsnotify.Event{Name: paths.GlobalSettings, Op: fsnotify.Write}
	snapshot := <-w.Events()
	if got := snapshot.Settings.DefaultModel; got != "acme/recovered" {
		t.Errorf("DefaultModel = %q, want acme/recovered", got)
	}
}
