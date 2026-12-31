package config

import (
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func selectionTestSnapshot() *Snapshot {
	return &Snapshot{
		Settings: &Settings{DefaultModel: "openai/base", DefaultEffort: "low"},
		Models: &Models{Providers: map[string]Provider{
			"openai": {Models: map[string]Model{
				"base": {Name: "Base"},
				"gpt":  {Name: "GPT", Efforts: []string{"low", "high"}, MaxContext: 200000},
			}},
			"anthropic": {Models: map[string]Model{
				"claude": {Name: "Claude", Efforts: []string{"medium"}},
			}},
		}},
	}
}

func TestShouldResolveModelPayloadWhenModelAndEffortAreValid(t *testing.T) {
	payload, err := ResolveModelPayload(selectionTestSnapshot(), "openai/gpt", "high")
	if err != nil {
		t.Fatalf("ResolveModelPayload() error = %v", err)
	}
	if payload.Model != "openai/gpt" || payload.Effort != "high" {
		t.Fatalf("payload = %+v, want openai/gpt high", payload)
	}
}

func TestShouldResolveModelPayloadWithDefaultsWhenEmpty(t *testing.T) {
	payload, err := ResolveModelPayload(selectionTestSnapshot(), "", "")
	if err != nil {
		t.Fatalf("ResolveModelPayload() error = %v", err)
	}
	if payload.Model != "openai/base" || payload.Effort != "low" {
		t.Fatalf("payload = %+v, want openai/base low", payload)
	}
}

func TestShouldRejectModelPayloadWhenModelUnknown(t *testing.T) {
	_, err := ResolveModelPayload(selectionTestSnapshot(), "openai/missing", "high")
	if !errors.Is(err, ErrInvalidModels) {
		t.Fatalf("error = %v, want ErrInvalidModels", err)
	}
}

func TestShouldRejectModelPayloadWhenEffortBogus(t *testing.T) {
	_, err := ResolveModelPayload(selectionTestSnapshot(), "openai/gpt", "bogus")
	if !errors.Is(err, protocol.ErrInvalidEffort) {
		t.Fatalf("error = %v, want ErrInvalidEffort", err)
	}
}

func TestShouldListAllModelsSortedWhenFilterEmpty(t *testing.T) {
	got, err := ListModels(selectionTestSnapshot(), "")
	if err != nil {
		t.Fatalf("ListModels() error = %v", err)
	}
	wantRefs := []string{"anthropic/claude", "openai/base", "openai/gpt"}
	if len(got) != len(wantRefs) {
		t.Fatalf("models = %+v, want refs %v", got, wantRefs)
	}
	for i, want := range wantRefs {
		if got[i].Ref != want {
			t.Fatalf("models[%d].Ref = %q, want %q", i, got[i].Ref, want)
		}
	}
	if got[2].MaxContext != 200000 {
		t.Fatalf("gpt MaxContext = %d, want 200000", got[2].MaxContext)
	}
	if len(got[2].Efforts) != 2 || got[2].Efforts[0] != "low" || got[2].Efforts[1] != "high" {
		t.Fatalf("gpt Efforts = %v, want [low high]", got[2].Efforts)
	}
}

func TestShouldListOnlyMatchingModelWhenFilterSet(t *testing.T) {
	got, err := ListModels(selectionTestSnapshot(), "openai/gpt")
	if err != nil {
		t.Fatalf("ListModels() error = %v", err)
	}
	if len(got) != 1 || got[0].Ref != "openai/gpt" {
		t.Fatalf("models = %+v, want only openai/gpt", got)
	}
}

func TestShouldRejectListModelsWhenFilterUnknown(t *testing.T) {
	_, err := ListModels(selectionTestSnapshot(), "openai/missing")
	if !errors.Is(err, ErrInvalidModels) {
		t.Fatalf("error = %v, want ErrInvalidModels", err)
	}
}

func TestShouldListNoModelsWhenSnapshotNil(t *testing.T) {
	got, err := ListModels(nil, "")
	if err != nil {
		t.Fatalf("ListModels(nil) error = %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("models = %+v, want empty", got)
	}
}
