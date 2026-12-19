package config

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestShouldWriteGlobalWhenNoScopeDefinesSettingKey(t *testing.T) {
	dir := t.TempDir()
	globalSettings := filepath.Join(dir, "global.json")
	projectSettings := filepath.Join(dir, "project.json")
	writeFile(t, globalSettings, `{"defaultModel":"acme/fast"}`)
	writeFile(t, projectSettings, `{"defaultModel":"acme/slow"}`)

	scope, err := SetSetting(LayerPaths{GlobalSettings: globalSettings, ProjectSettings: projectSettings}, "defaultEffort", "high")
	if err != nil {
		t.Fatalf("SetSetting error: %v", err)
	}
	if scope != ScopeGlobal {
		t.Errorf("scope = %q, want global", scope)
	}
	if got := readSettingsFile(t, globalSettings).DefaultEffort; got != "high" {
		t.Errorf("global DefaultEffort = %q, want high", got)
	}
	if got := readSettingsFile(t, projectSettings).DefaultEffort; got != "" {
		t.Errorf("project DefaultEffort = %q, want empty", got)
	}
}

func TestShouldRejectSettingKeyWhenParentIsNotObject(t *testing.T) {
	dir := t.TempDir()
	globalSettings := filepath.Join(dir, "global.json")
	writeFile(t, globalSettings, `{"defaultModel":"acme/fast"}`)

	_, err := SetSetting(LayerPaths{GlobalSettings: globalSettings}, "defaultModel.value", "x")
	if !errors.Is(err, ErrInvalidKey) {
		t.Errorf("SetSetting error = %v, want ErrInvalidKey", err)
	}
	if got := readSettingsFile(t, globalSettings).DefaultModel; got != "acme/fast" {
		t.Errorf("DefaultModel after failed write = %q, want acme/fast", got)
	}
}

func TestShouldKeepGlobalValueWhenProjectSettingsFileIsMissing(t *testing.T) {
	dir := t.TempDir()
	globalSettings := filepath.Join(dir, "global.json")
	writeFile(t, globalSettings, `{"defaultModel":"acme/fast"}`)

	snapshot, err := LoadLayers(LayerPaths{
		GlobalSettings:  globalSettings,
		ProjectSettings: filepath.Join(dir, "missing-project.json"),
	})
	if err != nil {
		t.Fatalf("LoadLayers error: %v", err)
	}
	if got := snapshot.Settings.DefaultModel; got != "acme/fast" {
		t.Errorf("DefaultModel = %q, want acme/fast", got)
	}
}

func TestShouldRejectBareDollarWhenDecodingProviderHeader(t *testing.T) {
	data := []byte(`{"providers":{"p":{"headers":{"X-Token":"$"}}}}`)
	_, err := DecodeModels(data)
	if !errors.Is(err, ErrInvalidModels) {
		t.Errorf("DecodeModels error = %v, want ErrInvalidModels", err)
	}
}

func TestShouldRejectInvalidMergedModelWhenLoadingLayers(t *testing.T) {
	dir := t.TempDir()
	globalModels := filepath.Join(dir, "global-models.json")
	projectModels := filepath.Join(dir, "project-models.json")
	writeFile(t, globalModels, `{"providers":{"p":{"models":{"m":{"name":"M","maxOutput":10}}}}}`)
	writeFile(t, projectModels, `{"providers":{"p":{"models":{"m":{"maxOutput":-1}}}}}`)

	_, err := LoadLayers(LayerPaths{GlobalModels: globalModels, ProjectModels: projectModels})
	if !errors.Is(err, ErrInvalidModels) {
		t.Errorf("LoadLayers error = %v, want ErrInvalidModels", err)
	}
}
