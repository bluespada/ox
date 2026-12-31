package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeLayerFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestShouldReturnCachedSnapshotWhenFilesUnchanged(t *testing.T) {
	cwd := t.TempDir()
	writeLayerFile(t, filepath.Join(cwd, ".ox", "settings.json"), `{"defaultModel":"openai/base"}`)

	first, err := Load(cwd)
	if err != nil {
		t.Fatalf("Load(first) error = %v", err)
	}
	second, err := Load(cwd)
	if err != nil {
		t.Fatalf("Load(second) error = %v", err)
	}
	if first != second {
		t.Fatalf("Load(second) = %p, want cached %p", second, first)
	}
}

func TestShouldReloadSnapshotWhenSettingsFileChanges(t *testing.T) {
	cwd := t.TempDir()
	path := filepath.Join(cwd, ".ox", "settings.json")
	writeLayerFile(t, path, `{"defaultModel":"openai/base"}`)

	first, err := Load(cwd)
	if err != nil {
		t.Fatalf("Load(first) error = %v", err)
	}
	writeLayerFile(t, path, `{"defaultModel":"openai/gpt"}`)
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}

	second, err := Load(cwd)
	if err != nil {
		t.Fatalf("Load(second) error = %v", err)
	}
	if first == second {
		t.Fatal("Load(second) returned cached snapshot after settings change")
	}
	if second.Settings.DefaultModel != "openai/gpt" {
		t.Fatalf("DefaultModel = %q, want openai/gpt", second.Settings.DefaultModel)
	}
}

func TestShouldReloadSnapshotWhenNewLayerFileAppears(t *testing.T) {
	cwd := t.TempDir()
	writeLayerFile(t, filepath.Join(cwd, ".ox", "settings.json"), `{"defaultModel":"openai/base"}`)

	first, err := Load(cwd)
	if err != nil {
		t.Fatalf("Load(first) error = %v", err)
	}
	writeLayerFile(t, filepath.Join(cwd, ".ox", "models.json"), `{"providers":{"openai":{"models":{"base":{"name":"Base"}}}}}`)

	second, err := Load(cwd)
	if err != nil {
		t.Fatalf("Load(second) error = %v", err)
	}
	if first == second {
		t.Fatal("Load(second) returned cached snapshot after models file appeared")
	}
	if second.Models == nil || second.Models.Providers["openai"].Models["base"].Name != "Base" {
		t.Fatalf("Models = %+v, want openai/base from the new file", second.Models)
	}
}
