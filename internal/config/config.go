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
)

// Settings is the root of settings.json.
type Settings struct {
	DefaultModel   string      `json:"defaultModel"`
	DefaultEffort  string      `json:"defaultEffort,omitempty"`
	DefaultShell   string      `json:"defaultShell,omitempty"`
	FullScreenMode bool        `json:"fullScreenMode,omitempty"`
	VisualStyle    VisualStyle `json:"visualStyle,omitempty"`
	Themes         string      `json:"themes,omitempty"`
	Runtime        *Runtime    `json:"runtime,omitempty"`
	Queue          *Queue      `json:"queue,omitempty"`
	Compaction     *Compaction `json:"compaction,omitempty"`
	Daemon         *Daemon     `json:"daemon,omitempty"`
}

func (s *Settings) validate() error {
	if s.DefaultModel != "" {
		provider, model, ok := strings.Cut(s.DefaultModel, "/")
		if !ok || provider == "" || model == "" {
			return fmt.Errorf("%w: defaultModel %q must be <provider-id>/<model-id>", ErrInvalidSettings, s.DefaultModel)
		}
	}
	if s.DefaultEffort != "" && !ValidEffort(s.DefaultEffort) {
		return fmt.Errorf("%w: defaultEffort %q is not an accepted level", ErrInvalidSettings, s.DefaultEffort)
	}
	if s.DefaultShell != "" && !filepath.IsAbs(s.DefaultShell) {
		return fmt.Errorf("%w: defaultShell %q must be an absolute path", ErrInvalidSettings, s.DefaultShell)
	}
	if !s.VisualStyle.Valid() {
		return fmt.Errorf("%w: visualStyle %q must be default, minimalist, or zen", ErrInvalidSettings, s.VisualStyle)
	}
	if err := s.Runtime.validate(); err != nil {
		return err
	}
	if err := s.Queue.validate(); err != nil {
		return err
	}
	if err := s.Daemon.validate(); err != nil {
		return err
	}
	return s.Compaction.validate()
}

// DecodeSettings parses a JSONC settings object.
func DecodeSettings(data []byte) (*Settings, error) {
	standard, err := hujson.Standardize(data)
	if err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}
	var s Settings
	if err := json.Unmarshal(standard, &s); err != nil {
		return nil, fmt.Errorf("settings: parse: %w", err)
	}
	if err := s.validate(); err != nil {
		return nil, err
	}
	return &s, nil
}

// LoadSettings reads settings.json. A missing file is an empty Settings.
func LoadSettings(path string) (*Settings, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Settings{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("settings: read %s: %w", path, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return &Settings{}, nil
	}
	settings, err := DecodeSettings(data)
	if err != nil {
		return nil, fmt.Errorf("settings: %s: %w", path, err)
	}
	return settings, nil
}
