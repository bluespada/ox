package config

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestShouldDecodeRuntimeSettingsWhenPresent(t *testing.T) {
	data := []byte(`{
		"defaultModel": "acme/m",
		"runtime": {
			"memoryLimit": 1024,
			"maxStackSize": 2048,
			"maxExecutionTime": 3000,
			"gcThreshold": 4096,
			"disableBuildCache": true,
			"closeOnContextDone": true,
			"cacheDir": "/cache",
			"sandbox": {"disableFs": true, "disableTime": true}
		}
	}`)

	settings, err := DecodeSettings(data)
	if err != nil {
		t.Fatalf("DecodeSettings error: %v", err)
	}
	if settings.Runtime == nil {
		t.Fatal("Runtime = nil, want decoded runtime settings")
	}
	got := settings.Runtime
	if got.MemoryLimit != 1024 || got.MaxStackSize != 2048 || got.MaxExecutionTime != 3000 || got.GCThreshold != 4096 {
		t.Errorf("limits = %d/%d/%d/%d, want 1024/2048/3000/4096", got.MemoryLimit, got.MaxStackSize, got.MaxExecutionTime, got.GCThreshold)
	}
	if !got.DisableBuildCache || !got.CloseOnContextDone || got.CacheDir != "/cache" {
		t.Errorf("flags/cache = %v/%v/%q, want true/true//cache", got.DisableBuildCache, got.CloseOnContextDone, got.CacheDir)
	}
	if got.Sandbox == nil || got.Sandbox.DisableFS == nil || !*got.Sandbox.DisableFS {
		t.Fatalf("sandbox disableFs = %+v, want pointer to true", got.Sandbox)
	}
	if got.Sandbox.DisableTime == nil || !*got.Sandbox.DisableTime {
		t.Errorf("sandbox disableTime = %v, want pointer to true", got.Sandbox.DisableTime)
	}
}

func TestShouldKeepRuntimeAbsentWhenSettingsOmitIt(t *testing.T) {
	settings, err := DecodeSettings([]byte(`{"defaultModel":"acme/m"}`))
	if err != nil {
		t.Fatalf("DecodeSettings error: %v", err)
	}
	if settings.Runtime != nil {
		t.Errorf("Runtime = %+v, want nil", settings.Runtime)
	}
}

func TestShouldKeepExplicitFalseSandboxFlagsWhenDecoded(t *testing.T) {
	settings, err := DecodeSettings([]byte(`{"runtime":{"sandbox":{"disableFs":false,"disableTime":false}}}`))
	if err != nil {
		t.Fatalf("DecodeSettings error: %v", err)
	}
	if settings.Runtime == nil || settings.Runtime.Sandbox == nil ||
		settings.Runtime.Sandbox.DisableFS == nil || *settings.Runtime.Sandbox.DisableFS ||
		settings.Runtime.Sandbox.DisableTime == nil || *settings.Runtime.Sandbox.DisableTime {
		t.Fatalf("Runtime = %+v, want sandbox pointers to false", settings.Runtime)
	}
}

func TestShouldRejectNegativeMemoryLimitWhenDecodingSettings(t *testing.T) {
	_, err := DecodeSettings([]byte(`{"runtime":{"memoryLimit":-1}}`))
	if !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("DecodeSettings error = %v, want ErrInvalidSettings", err)
	}
}

func TestShouldRejectNegativeMaxStackSizeWhenDecodingSettings(t *testing.T) {
	_, err := DecodeSettings([]byte(`{"runtime":{"maxStackSize":-1}}`))
	if !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("DecodeSettings error = %v, want ErrInvalidSettings", err)
	}
}

func TestShouldRejectNegativeMaxExecutionTimeWhenDecodingSettings(t *testing.T) {
	_, err := DecodeSettings([]byte(`{"runtime":{"maxExecutionTime":-1}}`))
	if !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("DecodeSettings error = %v, want ErrInvalidSettings", err)
	}
}

func TestShouldRejectNegativeGCThresholdWhenDecodingSettings(t *testing.T) {
	_, err := DecodeSettings([]byte(`{"runtime":{"gcThreshold":-1}}`))
	if !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("DecodeSettings error = %v, want ErrInvalidSettings", err)
	}
}

func TestShouldMergeRuntimeFieldsWhenLayersOverrideLeaf(t *testing.T) {
	dir := t.TempDir()
	global := filepath.Join(dir, "global.json")
	project := filepath.Join(dir, "project.json")
	writeFile(t, global, `{"runtime":{"memoryLimit":100,"maxExecutionTime":500,"sandbox":{"disableFs":true}}}`)
	writeFile(t, project, `{"runtime":{"memoryLimit":200,"sandbox":{"disableTime":true}}}`)

	snapshot, err := LoadLayers(LayerPaths{GlobalSettings: global, ProjectSettings: project})
	if err != nil {
		t.Fatalf("LoadLayers error: %v", err)
	}
	got := snapshot.Settings.Runtime
	if got == nil {
		t.Fatal("Runtime = nil, want merged runtime settings")
	}
	if got.MemoryLimit != 200 {
		t.Errorf("MemoryLimit = %d, want 200", got.MemoryLimit)
	}
	if got.MaxExecutionTime != 500 {
		t.Errorf("MaxExecutionTime = %d, want 500", got.MaxExecutionTime)
	}
	if got.Sandbox == nil || got.Sandbox.DisableFS == nil || !*got.Sandbox.DisableFS {
		t.Fatalf("Sandbox disableFs = %+v, want true from global", got.Sandbox)
	}
	if got.Sandbox.DisableTime == nil || !*got.Sandbox.DisableTime {
		t.Errorf("Sandbox disableTime = %v, want true from project", got.Sandbox.DisableTime)
	}
}

func TestShouldOverrideSandboxTrueWithFalseWhenProjectSetsFalse(t *testing.T) {
	dir := t.TempDir()
	global := filepath.Join(dir, "global.json")
	project := filepath.Join(dir, "project.json")
	writeFile(t, global, `{"runtime":{"sandbox":{"disableFs":true}}}`)
	writeFile(t, project, `{"runtime":{"sandbox":{"disableFs":false}}}`)

	snapshot, err := LoadLayers(LayerPaths{GlobalSettings: global, ProjectSettings: project})
	if err != nil {
		t.Fatalf("LoadLayers error: %v", err)
	}
	got := snapshot.Settings.Runtime
	if got == nil || got.Sandbox == nil || got.Sandbox.DisableFS == nil || *got.Sandbox.DisableFS {
		t.Fatalf("Runtime = %+v, want sandbox disableFs explicitly false", got)
	}
}
