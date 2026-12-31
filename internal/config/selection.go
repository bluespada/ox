package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/bluespada/ox/internal/protocol"
)

// Selection is the resolved provider, model, and effort for one run.
type Selection struct {
	ProviderID string
	ModelID    string
	Provider   Provider
	Model      Model
	Effort     string
}

// Load reads the layered settings and models files for cwd.
func Load(cwd string) (*Snapshot, error) {
	paths, err := DefaultLayerPaths(cwd)
	if err != nil {
		return nil, err
	}
	return loadLayersCached(paths)
}

// Select resolves ref and effort against snapshot. Empty ref and effort fall
// back to the configured defaults.
func Select(snapshot *Snapshot, ref, effort string) (Selection, error) {
	if ref == "" && snapshot != nil && snapshot.Settings != nil {
		ref = snapshot.Settings.DefaultModel
	}
	if ref == "" {
		return Selection{}, fmt.Errorf("%w: no model selected", ErrInvalidSettings)
	}
	providerID, modelID, ok := strings.Cut(ref, "/")
	if !ok || providerID == "" || modelID == "" {
		return Selection{}, fmt.Errorf("%w: model ref %q must be <provider-id>/<model-id>", ErrInvalidSettings, ref)
	}
	if snapshot == nil || snapshot.Models == nil {
		return Selection{}, fmt.Errorf("%w: provider %q not found", ErrInvalidModels, providerID)
	}
	provider, ok := snapshot.Models.Providers[providerID]
	if !ok {
		return Selection{}, fmt.Errorf("%w: provider %q not found", ErrInvalidModels, providerID)
	}
	model, ok := provider.Models[modelID]
	if !ok {
		return Selection{}, fmt.Errorf("%w: model %q not found", ErrInvalidModels, ref)
	}
	if effort == "" && snapshot.Settings != nil {
		effort = snapshot.Settings.DefaultEffort
	}
	return Selection{ProviderID: providerID, ModelID: modelID, Provider: provider, Model: model, Effort: effort}, nil
}

// ClientConfig resolves the provider's key and headers into a wire client
// configuration. With no resolver it applies today's behavior only:
// a $VAR names an env var, anything else is literal, and an unset env
// var resolves to an empty key so anonymous providers keep working.
func (s *Selection) ClientConfig() (protocol.ClientConfig, error) {
	return s.ClientConfigWith(nil)
}

// ClientConfigWith resolves the API key through r when r is set
// (keyring, env, file tiers via internal/auth). An empty resolver
// result falls through to the configured key; an unset $VAR falls
// through to an empty key. Headers always resolve $VAR from the env.
func (s *Selection) ClientConfigWith(r CredentialResolver) (protocol.ClientConfig, error) {
	key := ""
	if r != nil {
		v, err := r.Resolve(s.ProviderID, s.Provider.Key)
		if err != nil {
			return protocol.ClientConfig{}, fmt.Errorf("%w: provider %s key: %w", ErrInvalidModels, s.ProviderID, err)
		}
		key = v
	}
	if key == "" {
		v, err := ResolveEnvValue(s.Provider.Key)
		if err != nil {
			if !strings.HasPrefix(s.Provider.Key, "$") {
				return protocol.ClientConfig{}, fmt.Errorf("%w: provider %s key: %w", ErrInvalidModels, s.ProviderID, err)
			}
		} else {
			key = v
		}
	}
	headers := make(map[string]string, len(s.Provider.Headers))
	for name, value := range s.Provider.Headers {
		resolved, err := ResolveEnvValue(value)
		if err != nil {
			return protocol.ClientConfig{}, fmt.Errorf("%w: provider %s header %s: %w", ErrInvalidModels, s.ProviderID, name, err)
		}
		headers[name] = resolved
	}
	return protocol.ClientConfig{
		BaseURL: strings.TrimSpace(s.Provider.BaseURL),
		APIKey:  key,
		Headers: headers,
	}, nil
}

// ResolveEnvValue resolves a "$VAR" value from the environment and returns
// other values unchanged.
func ResolveEnvValue(value string) (string, error) {
	if !strings.HasPrefix(value, "$") {
		return value, nil
	}
	name := strings.TrimPrefix(value, "$")
	resolved, ok := os.LookupEnv(name)
	if !ok {
		return "", fmt.Errorf("environment variable %s is not set", name)
	}
	return resolved, nil
}
