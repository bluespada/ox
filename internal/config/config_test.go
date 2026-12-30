package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestShouldDecodeInputCapabilitiesWhenDecodingModels(t *testing.T) {
	data := []byte(`{"providers":{"p":{"models":{"m":{"input":["text","image"]}}}}}`)
	m, err := DecodeModels(data)
	if err != nil {
		t.Fatalf("DecodeModels error: %v", err)
	}
	model := m.Providers["p"].Models["m"]
	if !model.ValidInput("text") || !model.ValidInput("image") || model.ValidInput("audio") {
		t.Errorf("model = %+v, want text and image input only", model)
	}
}

func TestShouldRejectUnknownInputCapabilityWhenDecodingModels(t *testing.T) {
	data := []byte(`{"providers":{"p":{"models":{"m":{"input":["audio"]}}}}}`)
	_, err := DecodeModels(data)
	if !errors.Is(err, ErrInvalidModels) {
		t.Errorf("DecodeModels error = %v, want ErrInvalidModels", err)
	}
}

func TestShouldParseJSONCWhenDecodingSettings(t *testing.T) {
	data := []byte(`{
		// default model comment
		"defaultModel": "openai/gpt-5",
		"defaultEffort": "high",
	}`)
	s, err := DecodeSettings(data)
	if err != nil {
		t.Fatalf("DecodeSettings error: %v", err)
	}
	if s.DefaultModel != "openai/gpt-5" {
		t.Errorf("DefaultModel = %q, want %q", s.DefaultModel, "openai/gpt-5")
	}
	if s.DefaultEffort != "high" {
		t.Errorf("DefaultEffort = %q, want %q", s.DefaultEffort, "high")
	}
}

func TestShouldRejectMalformedDefaultModelWhenDecodingSettings(t *testing.T) {
	_, err := DecodeSettings([]byte(`{"defaultModel":"no-slash"}`))
	if !errors.Is(err, ErrInvalidSettings) {
		t.Errorf("DecodeSettings error = %v, want ErrInvalidSettings", err)
	}
}

func TestShouldReturnEmptySettingsWhenFileIsMissing(t *testing.T) {
	s, err := LoadSettings(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("LoadSettings error: %v", err)
	}
	if s.DefaultModel != "" || s.DefaultEffort != "" {
		t.Errorf("Settings = %+v, want empty", *s)
	}
}

func TestShouldParseJSONCWhenDecodingModels(t *testing.T) {
	data := []byte(`{
		"providers": {
			"9router": {
				// model line
				"name": "9Router",
				"baseUrl": "http://localhost:20128/v1",
				"wireApi": "openai",
				"key": "$OPENAI_API_KEY",
				"headers": {"X-Token": "$TOKEN"},
				"models": {
					"gpt-5": {"name": "GPT-5", "maxContext": 400000, "reasoning": true,},
				},
			},
		},
	}`)
	m, err := DecodeModels(data)
	if err != nil {
		t.Fatalf("DecodeModels error: %v", err)
	}
	provider := m.Providers["9router"]
	if provider.BaseURL != "http://localhost:20128/v1" {
		t.Errorf("BaseURL = %q, want localhost URL", provider.BaseURL)
	}
	if provider.Key != "$OPENAI_API_KEY" {
		t.Errorf("Key = %q, want $OPENAI_API_KEY", provider.Key)
	}
	if provider.Headers["X-Token"] != "$TOKEN" {
		t.Errorf("X-Token header = %q, want $TOKEN", provider.Headers["X-Token"])
	}
	model := provider.Models["gpt-5"]
	if model.Name != "GPT-5" || model.MaxContext != 400000 {
		t.Errorf("model = %+v, want GPT-5 maxContext 400000", model)
	}
	if model.Reasoning == nil || !*model.Reasoning {
		t.Errorf("Reasoning = %v, want true", model.Reasoning)
	}
}

func TestShouldRejectNegativeTokenLimitWhenDecodingModels(t *testing.T) {
	data := []byte(`{"providers":{"p":{"models":{"m":{"maxContext":-1}}}}}`)
	_, err := DecodeModels(data)
	if !errors.Is(err, ErrInvalidModels) {
		t.Errorf("DecodeModels error = %v, want ErrInvalidModels", err)
	}
}

func TestShouldRejectBareDollarWhenDecodingProviderKey(t *testing.T) {
	data := []byte(`{"providers":{"p":{"key":"$"}}}`)
	_, err := DecodeModels(data)
	if !errors.Is(err, ErrInvalidModels) {
		t.Errorf("DecodeModels error = %v, want ErrInvalidModels", err)
	}
}

func TestShouldMergeProjectValuesOverGlobalWhenLoadingLayers(t *testing.T) {
	dir := t.TempDir()
	globalSettings := filepath.Join(dir, "global-settings.json")
	projectSettings := filepath.Join(dir, "project-settings.json")
	globalModels := filepath.Join(dir, "global-models.json")
	projectModels := filepath.Join(dir, "project-models.json")

	writeFile(t, globalModels, `{
		"providers": {
			"acme": {
				"name": "Global Acme",
				"baseUrl": "https://global.example",
				"wireApi": "openai",
				"models": {
					"fast": {"name": "Global Fast", "maxContext": 100},
					"slow": {"name": "Global Slow", "maxContext": 200},
				},
			},
		},
	}`)
	writeFile(t, projectModels, `{
		"providers": {
			"acme": {
				"baseUrl": "https://project.example",
				"models": {
					"fast": {"maxContext": 300},
					"new": {"name": "Project New"},
				},
			},
		},
	}`)
	writeFile(t, globalSettings, `{"defaultModel":"acme/fast","defaultEffort":"low"}`)
	writeFile(t, projectSettings, `{"defaultModel":"acme/slow"}`)

	snapshot, err := LoadLayers(LayerPaths{
		GlobalSettings:  globalSettings,
		ProjectSettings: projectSettings,
		GlobalModels:    globalModels,
		ProjectModels:   projectModels,
	})
	if err != nil {
		t.Fatalf("LoadLayers error: %v", err)
	}
	if snapshot.Settings.DefaultModel != "acme/slow" {
		t.Errorf("DefaultModel = %q, want acme/slow", snapshot.Settings.DefaultModel)
	}
	if snapshot.Settings.DefaultEffort != "low" {
		t.Errorf("DefaultEffort = %q, want low", snapshot.Settings.DefaultEffort)
	}
	acme := snapshot.Models.Providers["acme"]
	if acme.Name != "Global Acme" || acme.BaseURL != "https://project.example" {
		t.Errorf("provider = %+v, want merged name/baseUrl", acme)
	}
	if acme.Models["fast"].Name != "Global Fast" || acme.Models["fast"].MaxContext != 300 {
		t.Errorf("fast model = %+v, want merged name/maxContext", acme.Models["fast"])
	}
	if acme.Models["slow"].Name != "Global Slow" {
		t.Errorf("slow model = %+v, want retained global", acme.Models["slow"])
	}
	if acme.Models["new"].Name != "Project New" {
		t.Errorf("new model = %+v, want project value", acme.Models["new"])
	}
}

func TestShouldWriteProjectWhenProjectDefinesSettingKey(t *testing.T) {
	dir := t.TempDir()
	globalSettings := filepath.Join(dir, "global.json")
	projectSettings := filepath.Join(dir, "project.json")
	writeFile(t, globalSettings, `{"defaultModel":"acme/fast","defaultEffort":"low"}`)
	writeFile(t, projectSettings, `{"defaultModel":"acme/slow"}`)

	scope, err := SetSetting(LayerPaths{GlobalSettings: globalSettings, ProjectSettings: projectSettings}, "defaultModel", "acme/other")
	if err != nil {
		t.Fatalf("SetSetting error: %v", err)
	}
	if scope != ScopeProject {
		t.Errorf("scope = %q, want project", scope)
	}
	got := readSettingsFile(t, projectSettings)
	if got.DefaultModel != "acme/other" {
		t.Errorf("project DefaultModel = %q, want acme/other", got.DefaultModel)
	}
}

func TestShouldWriteGlobalWhenOnlyGlobalDefinesSettingKey(t *testing.T) {
	dir := t.TempDir()
	globalSettings := filepath.Join(dir, "global.json")
	projectSettings := filepath.Join(dir, "project.json")
	writeFile(t, globalSettings, `{"defaultEffort":"low"}`)
	writeFile(t, projectSettings, `{"defaultModel":"acme/slow"}`)

	scope, err := SetSetting(LayerPaths{GlobalSettings: globalSettings, ProjectSettings: projectSettings}, "defaultEffort", "high")
	if err != nil {
		t.Fatalf("SetSetting error: %v", err)
	}
	if scope != ScopeGlobal {
		t.Errorf("scope = %q, want global", scope)
	}
	got := readSettingsFile(t, globalSettings)
	if got.DefaultEffort != "high" {
		t.Errorf("global DefaultEffort = %q, want high", got.DefaultEffort)
	}
}

func TestShouldRejectEmptyPathSegmentWhenSettingKeyIsMalformed(t *testing.T) {
	_, err := SetSetting(LayerPaths{GlobalSettings: filepath.Join(t.TempDir(), "s.json")}, "a..b", 1)
	if !errors.Is(err, ErrInvalidKey) {
		t.Errorf("SetSetting error = %v, want ErrInvalidKey", err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile(%s) error: %v", path, err)
	}
}

func readSettingsFile(t *testing.T, path string) *Settings {
	t.Helper()
	s, err := LoadSettings(path)
	if err != nil {
		t.Fatalf("LoadSettings(%s) error: %v", path, err)
	}
	return s
}
