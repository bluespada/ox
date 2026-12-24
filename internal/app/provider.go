package app

import (
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/providers"
	"github.com/bluespada/ox/internal/schema/transport"
)

type selection struct {
	providerID string
	modelID    string
	provider   config.Provider
	model      config.Model
}

// providerRegistry returns the registry the app resolves wire APIs through,
// falling back to the bundled one for an App built without one.
func (a *App) providerRegistry() *providers.Registry {
	if a.providers != nil {
		return a.providers
	}
	return providers.Default()
}

// selectionStore returns the runtime override store for the active session,
// building it on first use.
func (a *App) selectionStore() *agent.SelectionStore {
	a.modelMu.Lock()
	defer a.modelMu.Unlock()
	if a.selection == nil {
		a.selection = &agent.SelectionStore{}
	}
	return a.selection
}

// currentSelection returns the model and effort in force: the runtime
// override, then the flag, then the configured default.
func (a *App) currentSelection() agent.Selection {
	return agent.ResolveSelection(a.selectionStore().Override(), a.flagSelection(), a.defaultSelection())
}

// modelRef returns the model reference in force: the runtime override, then
// the -model flag. An empty result leaves the configured default to
// selectModel.
func (a *App) modelRef() string {
	return agent.ResolveSelection(a.selectionStore().Override(), a.flagSelection(), agent.Selection{}).Model
}

// modelOverrideValue returns the current /model choice, empty when none.
func (a *App) modelOverrideValue() string { return a.selectionStore().Override().Model }

// modelOverrideSet records the /model choice for the active session.
func (a *App) modelOverrideSet(ref string) { a.selectionStore().SetModel(ref) }

// effortOverrideSet records the /effort choice for the active session.
func (a *App) effortOverrideSet(level string) { a.selectionStore().SetEffort(level) }

// effortOverrideValue returns the current /effort choice, empty when none.
func (a *App) effortOverrideValue() string { return a.selectionStore().Override().Effort }

// clearOverrides drops the runtime model and effort choices, so a new session
// follows the flags and settings again.
func (a *App) clearOverrides() { a.selectionStore().Clear() }

// flagSelection returns the model and effort passed as command-line flags.
func (a *App) flagSelection() agent.Selection {
	return agent.Selection{Model: a.opts.Model, Effort: a.opts.Effort}
}

// defaultSelection returns the model and effort from the configured settings.
func (a *App) defaultSelection() agent.Selection {
	if snapshot := a.currentSnapshot(); snapshot != nil && snapshot.Settings != nil {
		return agent.Selection{Model: snapshot.Settings.DefaultModel, Effort: snapshot.Settings.DefaultEffort}
	}
	return agent.Selection{}
}

// modelRefs returns every configured model reference, provider/model form,
// sorted for a stable menu and list.
func (a *App) modelRefs() []string {
	snapshot := a.currentSnapshot()
	if snapshot == nil || snapshot.Models == nil {
		return nil
	}
	refs := make([]string, 0, len(snapshot.Models.Providers))
	for providerID, provider := range snapshot.Models.Providers {
		for modelID := range provider.Models {
			refs = append(refs, providerID+"/"+modelID)
		}
	}
	sort.Strings(refs)
	return refs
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

func (s *selection) streamFunc(registry *providers.Registry, httpClient *http.Client, lookupEnv func(string) (string, bool)) (agent.StreamFunc, error) {
	cfg, err := s.clientConfig(httpClient, lookupEnv)
	if err != nil {
		return nil, err
	}
	stream, err := registry.Resolve(transport.WireAPI(s.provider.WireAPI), cfg)
	if err != nil {
		return nil, fmt.Errorf("%w: provider %s", err, s.providerID)
	}
	return stream, nil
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
