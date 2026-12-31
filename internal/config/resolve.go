package config

import (
	"fmt"
	"slices"
	"strings"

	"github.com/bluespada/ox/internal/protocol"
)

// ResolveModelPayload validates model and effort against snapshot and returns
// the resolved pair. An empty model or effort falls back to the configured
// default.
func ResolveModelPayload(snapshot *Snapshot, model, effort string) (protocol.ModelPayload, error) {
	effort = strings.TrimSpace(effort)
	if _, err := protocol.EffortEnabled(effort); err != nil {
		return protocol.ModelPayload{}, err
	}
	sel, err := Select(snapshot, strings.TrimSpace(model), effort)
	if err != nil {
		return protocol.ModelPayload{}, err
	}
	return protocol.ModelPayload{Model: sel.ProviderID + "/" + sel.ModelID, Effort: sel.Effort}, nil
}

// ListModels lists the configured models with the effort levels each offers.
// A non-empty model narrows the answer to that ref. Refs come back sorted so
// completion order is stable.
func ListModels(snapshot *Snapshot, model string) ([]protocol.ModelInfo, error) {
	var out []protocol.ModelInfo
	if snapshot == nil || snapshot.Models == nil {
		return out, nil
	}
	for providerID, provider := range snapshot.Models.Providers {
		for modelID, entry := range provider.Models {
			ref := providerID + "/" + modelID
			if model != "" && ref != model {
				continue
			}
			out = append(out, protocol.ModelInfo{
				Ref:        ref,
				Name:       entry.Name,
				Efforts:    append([]string(nil), entry.ModelEfforts()...),
				MaxContext: entry.MaxContext,
			})
		}
	}
	if model != "" && len(out) == 0 {
		return nil, fmt.Errorf("%w: model %q not found", ErrInvalidModels, model)
	}
	slices.SortFunc(out, func(a, b protocol.ModelInfo) int { return strings.Compare(a.Ref, b.Ref) })
	return out, nil
}
