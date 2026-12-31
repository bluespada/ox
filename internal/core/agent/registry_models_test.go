package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/transport"
)

func startModelsPool(t *testing.T) (pool *Registry, sessionID string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	writePromptFile(t, home+"/.ox/models.json", `{"providers":{"openai":{"models":{"base":{"name":"Base"},"gpt":{"name":"GPT","efforts":["low","high"]}}},"anthropic":{"models":{"claude":{"name":"Claude","efforts":["medium"]}}}}}`)
	ctx := context.Background()
	hub := transport.New()
	t.Cleanup(hub.Close)
	rt := newTestManager()
	t.Cleanup(func() { _ = rt.Close(context.TODO()) })
	pool = newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	t.Cleanup(pool.Close)
	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	return pool, ref.SessionID
}

func TestShouldListModelsSortedWithTheirEfforts(t *testing.T) {
	pool, session := startModelsPool(t)
	got, err := pool.Models(context.Background(), session, "")
	if err != nil {
		t.Fatalf("Models() error = %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("Models() = %+v, want 3 models", got)
	}
	if got[0].Ref != "anthropic/claude" || got[1].Ref != "openai/base" || got[2].Ref != "openai/gpt" {
		t.Fatalf("Models() = %+v, want refs sorted by provider/model", got)
	}
	if strings.Join(got[1].Efforts, ",") != "off,minimal,low,medium,high,xhigh,max" {
		t.Fatalf("openai/base efforts = %v, want every level when the model lists none", got[1].Efforts)
	}
	if strings.Join(got[2].Efforts, ",") != "low,high" {
		t.Fatalf("openai/gpt efforts = %v, want the configured low,high", got[2].Efforts)
	}
}

func TestShouldFilterModelsToTheNamedRef(t *testing.T) {
	pool, session := startModelsPool(t)
	got, err := pool.Models(context.Background(), session, "openai/gpt")
	if err != nil {
		t.Fatalf("Models() error = %v", err)
	}
	if len(got) != 1 || got[0].Ref != "openai/gpt" || strings.Join(got[0].Efforts, ",") != "low,high" {
		t.Fatalf("Models(openai/gpt) = %+v, want only gpt with low,high", got)
	}
	if _, err := pool.Models(context.Background(), session, "openai/missing"); err == nil {
		t.Fatal("Models(unknown ref) error = nil, want not found")
	}
	if _, err := pool.Models(context.Background(), "missing", ""); err == nil {
		t.Fatal("Models(unknown session) error = nil, want unknown session")
	}
}

func TestShouldKeepModelEffortsEmptyWhenTheCatalogIsEmpty(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	hub := transport.New()
	defer hub.Close()
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()
	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	got, err := pool.Models(ctx, ref.SessionID, "")
	if err != nil {
		t.Fatalf("Models() error = %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("Models() = %+v, want none without a catalog", got)
	}
}
