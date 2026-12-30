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

// Model is one model entry under a provider id. Efforts limits the
// reasoning levels the model offers; empty offers every configured level.
type Model struct {
	Name       string     `json:"name"`
	Input      []string   `json:"input,omitempty"`
	MaxContext int        `json:"maxContext,omitempty"`
	MaxOutput  int        `json:"maxOutput,omitempty"`
	Reasoning  *bool      `json:"reasoning,omitempty"`
	Efforts    []string   `json:"efforts,omitempty"`
	FastMode   bool       `json:"fastMode,omitempty"`
	Cost       *ModelCost `json:"cost,omitempty"`
}

// ValidInput reports whether kind is in the model's declared input
// capabilities. An empty Input means capabilities are unspecified.
func (m *Model) ValidInput(kind string) bool {
	for _, value := range m.Input {
		if value == kind {
			return true
		}
	}
	return false
}

// ModelCost holds a model's price in USD per million tokens. An absent Cost
// means the rate is unknown, not free.
type ModelCost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
}

func (c *ModelCost) validate() error {
	if c.Input < 0 || c.Output < 0 || c.CacheRead < 0 || c.CacheWrite < 0 {
		return fmt.Errorf("%w: negative cost", ErrInvalidModels)
	}
	return nil
}

func (m *Model) validate() error {
	if m.MaxContext < 0 || m.MaxOutput < 0 {
		return fmt.Errorf("%w: negative token limit", ErrInvalidModels)
	}
	for _, kind := range m.Input {
		if kind != "text" && kind != "image" {
			return fmt.Errorf("%w: input %q is not an accepted capability", ErrInvalidModels, kind)
		}
	}
	for _, level := range m.Efforts {
		if !ValidEffort(level) {
			return fmt.Errorf("%w: effort %q is not an accepted level", ErrInvalidModels, level)
		}
	}
	if m.Cost != nil {
		return m.Cost.validate()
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
