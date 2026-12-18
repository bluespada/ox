package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/tailscale/hujson"
)

// Models is the root of models.json.
type Models struct {
	Providers map[string]Provider `json:"providers"`
}

func (m Models) validate() error {
	for id, provider := range m.Providers {
		if err := provider.validate(id); err != nil {
			return err
		}
	}
	return nil
}

// Model is one model entry under a provider id.
type Model struct {
	Name       string `json:"name"`
	MaxContext int    `json:"maxContext,omitempty"`
	MaxOutput  int    `json:"maxOutput,omitempty"`
	Reasoning  *bool  `json:"reasoning,omitempty"`
	FastMode   bool   `json:"fastMode,omitempty"`
}

func (m Model) validate() error {
	if m.MaxContext < 0 || m.MaxOutput < 0 {
		return fmt.Errorf("%w: negative token limit", ErrInvalidModels)
	}
	return nil
}

// DecodeModels parses a JSONC models object.
func DecodeModels(data []byte) (*Models, error) {
	standard, err := hujson.Standardize(data)
	if err != nil {
		return nil, fmt.Errorf("models: %w", err)
	}
	var m Models
	if err := json.Unmarshal(standard, &m); err != nil {
		return nil, fmt.Errorf("models: parse: %w", err)
	}
	if err := m.validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// LoadModels reads models.json. A missing file is an empty catalog.
func LoadModels(path string) (*Models, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Models{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("models: read %s: %w", path, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return &Models{}, nil
	}
	models, err := DecodeModels(data)
	if err != nil {
		return nil, fmt.Errorf("models: %s: %w", path, err)
	}
	return models, nil
}
