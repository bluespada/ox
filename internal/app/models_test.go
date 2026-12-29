package app

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/transport"
)

func startModelsPool(t *testing.T) (pool *agentPool, sessionID string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	writePromptFile(t, home+"/.ox/models.json", `{"providers":{"openai":{"models":{"base":{"name":"Base"},"gpt":{"name":"GPT","efforts":["low","high"]}}},"anthropic":{"models":{"claude":{"name":"Claude","efforts":["medium"]}}}}}`)
	ctx := context.Background()
	hub := transport.New()
	t.Cleanup(hub.Close)
	rt := newRuntimeService()
	t.Cleanup(rt.shutdown)
	pool = newAgentPool(ctx, hub, rt, &Options{})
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
	rt := newRuntimeService()
	defer rt.shutdown()
	pool := newAgentPool(ctx, hub, rt, &Options{})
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
func TestShouldPrintModelsThroughTheLocalConnection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writePromptFile(t, home+"/.ox/models.json", `{"providers":{"openai":{"models":{"gpt":{"name":"GPT","efforts":["low","high"]}}},"anthropic":{"models":{"claude":{"name":"Claude"}}}}}`)
	cwd := t.TempDir()
	app := NewApp(&Options{NoDaemon: true, NoSession: true})
	conn, err := app.wire(context.Background(), cwd, false, nil)
	if err != nil {
		t.Fatalf("wire() error = %v", err)
	}
	defer conn.Cleanup()
	var out bytes.Buffer
	if err := printModels(context.Background(), conn, cwd, true, &out); err != nil {
		t.Fatalf("printModels() error = %v", err)
	}
	want := "anthropic/claude\nopenai/gpt (low,high)\n"
	if out.String() != want {
		t.Fatalf("printModels() = %q, want %q", out.String(), want)
	}
	if strings.Count(out.String(), "\n") != 2 {
		t.Fatalf("printModels() wrote %d lines, want 2", strings.Count(out.String(), "\n"))
	}
}
