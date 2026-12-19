package app

import (
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	anthropiccompat "github.com/bluespada/ox/internal/providers/anthropic-compat"
	openaicompat "github.com/bluespada/ox/internal/providers/openai-compat"
	"github.com/bluespada/ox/internal/schema/transport"
)

type selection struct {
	providerID string
	modelID    string
	provider   config.Provider
	model      config.Model
}

func selectModel(snapshot *config.Snapshot, ref string) (selection, error) {
	if ref == "" && snapshot != nil && snapshot.Settings != nil {
		ref = snapshot.Settings.DefaultModel
	}
	if ref == "" {
		return selection{}, ErrNoModel
	}
	providerID, modelID, ok := strings.Cut(ref, "/")
	if !ok || providerID == "" || modelID == "" {
		return selection{}, fmt.Errorf("%w: %q", ErrInvalidModelRef, ref)
	}
	if snapshot == nil || snapshot.Models == nil {
		return selection{}, fmt.Errorf("%w: %q", ErrProviderNotFound, providerID)
	}
	provider, ok := snapshot.Models.Providers[providerID]
	if !ok {
		return selection{}, fmt.Errorf("%w: %q", ErrProviderNotFound, providerID)
	}
	model, ok := provider.Models[modelID]
	if !ok {
		return selection{}, fmt.Errorf("%w: %q", ErrModelNotFound, ref)
	}
	return selection{
		providerID: providerID,
		modelID:    modelID,
		provider:   provider,
		model:      model,
	}, nil
}

func (s *selection) transportModel() transport.Model {
	reasoning := s.model.Reasoning != nil && *s.model.Reasoning
	return transport.Model{ID: s.modelID, Reasoning: reasoning, MaxOutput: s.model.MaxOutput}
}

func (s *selection) clientConfig(httpClient *http.Client, lookupEnv func(string) (string, bool)) (transport.ClientConfig, error) {
	key, err := resolveEnvValue(s.provider.Key, lookupEnv)
	if err != nil {
		return transport.ClientConfig{}, fmt.Errorf("%w: provider %s key", err, s.providerID)
	}
	headers := make(map[string]string, len(s.provider.Headers))
	for name, value := range s.provider.Headers {
		resolved, err := resolveEnvValue(value, lookupEnv)
		if err != nil {
			return transport.ClientConfig{}, fmt.Errorf("%w: provider %s header %s", err, s.providerID, name)
		}
		headers[name] = resolved
	}
	return transport.ClientConfig{
		BaseURL:    strings.TrimSpace(s.provider.BaseURL),
		APIKey:     key,
		Headers:    headers,
		HTTPClient: httpClient,
	}, nil
}

func (s *selection) streamFunc(httpClient *http.Client, lookupEnv func(string) (string, bool)) (agent.StreamFunc, error) {
	cfg, err := s.clientConfig(httpClient, lookupEnv)
	if err != nil {
		return nil, err
	}
	switch transport.WireAPI(s.provider.WireAPI) {
	case transport.OpenAIResponses:
		client := openaicompat.New(cfg)
		return client.StreamResponses, nil
	case transport.OpenAICompletions:
		client := openaicompat.New(cfg)
		return client.StreamCompletions, nil
	case transport.AnthropicMessages:
		client := anthropiccompat.New(cfg)
		return client.StreamMessages, nil
	default:
		return nil, fmt.Errorf("%w: provider %s wireApi %q", ErrUnknownWireAPI, s.providerID, s.provider.WireAPI)
	}
}

func resolveEnvValue(value string, lookupEnv func(string) (string, bool)) (string, error) {
	if !strings.HasPrefix(value, "$") {
		return value, nil
	}
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	name := strings.TrimPrefix(value, "$")
	resolved, ok := lookupEnv(name)
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrEnvNotSet, name)
	}
	return resolved, nil
}
