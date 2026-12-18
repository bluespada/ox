package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tailscale/hujson"

	"github.com/bluespada/ox/internal/util/resolve"
)

// Scope names the file layer an operation reads or writes.
type Scope string

const (
	// ScopeGlobal is ~/.ox/settings.json or ~/.ox/models.json.
	ScopeGlobal Scope = "global"
	// ScopeProject is <cwd>/.ox/settings.json or <cwd>/.ox/models.json.
	ScopeProject Scope = "project"
)

// LayerPaths holds the global and project settings and models files. An empty
// project path disables that project file.
type LayerPaths struct {
	GlobalSettings  string
	ProjectSettings string
	GlobalModels    string
	ProjectModels   string
}

// Snapshot is one merged view of settings.json and models.json.
type Snapshot struct {
	Settings *Settings
	Models   *Models
}

// DefaultLayerPaths returns the global .ox files and the project files under
// cwd when cwd is non-empty.
func DefaultLayerPaths(cwd string) (LayerPaths, error) {
	resolver, err := resolve.Default()
	if err != nil {
		return LayerPaths{}, err
	}
	paths := LayerPaths{
		GlobalSettings: resolver.SettingsFile(),
		GlobalModels:   resolver.ModelsFile(),
	}
	if cwd == "" {
		return paths, nil
	}
	projectSettings, err := resolve.ProjectSettingsFile(cwd)
	if err != nil {
		return LayerPaths{}, err
	}
	projectModels, err := resolve.ProjectModelsFile(cwd)
	if err != nil {
		return LayerPaths{}, err
	}
	paths.ProjectSettings = projectSettings
	paths.ProjectModels = projectModels
	return paths, nil
}

// LoadLayers merges global and project files. Project fields override global
// fields and nested objects merge per leaf field.
func LoadLayers(paths LayerPaths) (*Snapshot, error) {
	settings, err := mergeInto[Settings](paths.GlobalSettings, paths.ProjectSettings)
	if err != nil {
		return nil, err
	}
	if err := settings.validate(); err != nil {
		return nil, err
	}
	models, err := mergeInto[Models](paths.GlobalModels, paths.ProjectModels)
	if err != nil {
		return nil, err
	}
	if err := models.validate(); err != nil {
		return nil, err
	}
	return &Snapshot{Settings: settings, Models: models}, nil
}

func mergeInto[T any](globalPath, projectPath string) (*T, error) {
	global, err := readRawObject(globalPath)
	if err != nil {
		return nil, err
	}
	project, err := readRawObject(projectPath)
	if err != nil {
		return nil, err
	}
	merged := mergeObjects(global, project)
	data, err := json.Marshal(merged)
	if err != nil {
		return nil, fmt.Errorf("config: encode merged: %w", err)
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("config: decode merged: %w", err)
	}
	return &out, nil
}

type rawObject map[string]json.RawMessage

// SetSetting writes value for a dotted key to the highest-priority settings
// scope that already defines the key, else global.
func SetSetting(paths LayerPaths, key string, value any) (Scope, error) {
	parts := strings.Split(key, ".")
	for _, part := range parts {
		if part == "" {
			return "", fmt.Errorf("%w: %q", ErrInvalidKey, key)
		}
	}
	global, err := readRawObject(paths.GlobalSettings)
	if err != nil {
		return "", err
	}
	project, err := readRawObject(paths.ProjectSettings)
	if err != nil {
		return "", err
	}
	scope := ScopeGlobal
	target := global
	path := paths.GlobalSettings
	if paths.ProjectSettings != "" {
		found, err := hasPath(project, parts)
		if err != nil {
			return "", err
		}
		if found {
			scope = ScopeProject
			target = project
			path = paths.ProjectSettings
		}
	}
	if _, err := hasPath(target, parts); err != nil {
		return "", err
	}
	if err := setPath(target, parts, value); err != nil {
		return "", err
	}
	if err := writeRawObject(path, target); err != nil {
		return "", err
	}
	return scope, nil
}

func readRawObject(path string) (rawObject, error) {
	if path == "" {
		return rawObject{}, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return rawObject{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}
	standard, err := hujson.Standardize(data)
	if err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}
	if len(bytes.TrimSpace(standard)) == 0 {
		return rawObject{}, nil
	}
	var obj rawObject
	if err := json.Unmarshal(standard, &obj); err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}
	if obj == nil {
		obj = rawObject{}
	}
	return obj, nil
}

func mergeObjects(base, override rawObject) rawObject {
	merged := make(rawObject, len(base)+len(override))
	for k, v := range base {
		merged[k] = v
	}
	for k, v := range override {
		baseObj, baseOK := asObject(merged[k])
		overrideObj, overrideOK := asObject(v)
		if baseOK && overrideOK {
			nested, err := json.Marshal(mergeObjects(baseObj, overrideObj))
			if err == nil {
				merged[k] = nested
				continue
			}
		}
		merged[k] = v
	}
	return merged
}

func asObject(raw json.RawMessage) (rawObject, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	var obj rawObject
	if err := json.Unmarshal(trimmed, &obj); err != nil || obj == nil {
		return nil, false
	}
	return obj, true
}

func hasPath(obj rawObject, parts []string) (bool, error) {
	if len(parts) == 0 {
		return false, nil
	}
	raw, ok := obj[parts[0]]
	if !ok {
		return false, nil
	}
	if len(parts) == 1 {
		return true, nil
	}
	child, ok := asObject(raw)
	if !ok {
		return false, fmt.Errorf("%w: %s is not an object", ErrInvalidKey, parts[0])
	}
	return hasPath(child, parts[1:])
}

func setPath(obj rawObject, parts []string, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("config: encode %s: %w", strings.Join(parts, "."), err)
	}
	if len(parts) == 1 {
		obj[parts[0]] = encoded
		return nil
	}
	if child, ok := asObject(obj[parts[0]]); ok {
		if err := setPath(child, parts[1:], value); err != nil {
			return err
		}
		nested, err := json.Marshal(child)
		if err != nil {
			return fmt.Errorf("config: encode %s: %w", parts[0], err)
		}
		obj[parts[0]] = nested
		return nil
	}
	child := rawObject{}
	if err := setPath(child, parts[1:], value); err != nil {
		return err
	}
	nested, err := json.Marshal(child)
	if err != nil {
		return fmt.Errorf("config: encode %s: %w", parts[0], err)
	}
	obj[parts[0]] = nested
	return nil
}

func writeRawObject(path string, obj rawObject) error {
	data, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return fmt.Errorf("config: encode %s: %w", path, err)
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("config: write %s: %w", path, err)
	}
	return nil
}
