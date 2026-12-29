package app

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldUseConfiguredCompactionModelWhenSet(t *testing.T) {
	pool, _ := newSpawnTestPool(t)
	ctx := context.Background()
	cwd := t.TempDir()
	writePromptFile(t, cwd+"/.ox/settings.json", `{"compaction":{"model":"openai/small","effort":"low"}}`)
	writePromptFile(t, cwd+"/.ox/models.json", `{"providers":{"openai":{"models":{"small":{"name":"Small"}}}}}`)
	ref, err := pool.NewAgent(ctx, "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	svc := pool.agents[ref.SessionID]

	cfg, err := compactionPolicy(svc.cwd, svc.sessions)

	if err != nil {
		t.Fatalf("compactionPolicy() error = %v", err)
	}
	if cfg.Model != "openai/small" || cfg.Effort != "low" {
		t.Fatalf("policy model/effort = %q/%q, want openai/small low", cfg.Model, cfg.Effort)
	}
}

func TestShouldKeepSessionSelectionWhenCompactionModelUnset(t *testing.T) {
	pool, _ := newSpawnTestPool(t)
	ctx := context.Background()
	cwd := t.TempDir()
	writePromptFile(t, cwd+"/.ox/models.json", `{"providers":{"openai":{"models":{"small":{"name":"Small"}}}}}`)
	ref, err := pool.NewAgent(ctx, "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	svc := pool.agents[ref.SessionID]
	if err := svc.sessions.SetSelection("openai/small", "high"); err != nil {
		t.Fatalf("SetSelection() error = %v", err)
	}

	cfg, err := compactionPolicy(svc.cwd, svc.sessions)

	if err != nil {
		t.Fatalf("compactionPolicy() error = %v", err)
	}
	if cfg.Model != "openai/small" || cfg.Effort != "high" {
		t.Fatalf("policy model/effort = %q/%q, want the session selection openai/small high", cfg.Model, cfg.Effort)
	}
}

func TestShouldSelectTheCompactionModelOnTheSpawnedSummarizerChild(t *testing.T) {
	pool, hub := newSpawnTestPool(t)
	ctx := context.Background()
	cwd := t.TempDir()
	writePromptFile(t, cwd+"/.ox/settings.json", `{"defaultModel":"openai/base","compaction":{"model":"openai/small","effort":"low"}}`)
	writePromptFile(t, cwd+"/.ox/models.json", `{"providers":{"openai":{"baseUrl":"http://127.0.0.1:1","models":{"base":{"name":"Base"},"small":{"name":"Small"}}}}}`)
	parent, err := pool.NewAgent(ctx, "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent(parent) error = %v", err)
	}
	stream, cancel := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent, FromSeq: hub.Seq(protocol.ChannelAgent)})
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _, _ = pool.summarizeWith(ctx, parent.SessionID, "openai/small", "low", "system", "prompt")
	}()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case env := <-stream:
			if env.Topic != protocol.TopicModelChanged || env.SessionID == parent.SessionID {
				continue
			}
			var payload protocol.ModelPayload
			if err := env.Decode(&payload); err != nil {
				t.Fatalf("Decode() error = %v", err)
			}
			if payload.Model != "openai/small" || payload.Effort != "low" {
				t.Fatalf("child selection = %q/%q, want openai/small low", payload.Model, payload.Effort)
			}
			return
		case <-deadline:
			t.Fatal("summarizer child never published its model selection")
		}
	}
}
