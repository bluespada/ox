package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

func TestCompactionPolicyShouldMapSettingsAndSelection(t *testing.T) {
	pool, _ := newSpawnTestPool(t)
	ctx := context.Background()
	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	svc := pool.agents[ref.SessionID]

	cfg, err := compactionPolicy(svc.cwd, svc.sessions)

	if err != nil {
		t.Fatalf("compactionPolicy() error = %v", err)
	}
	if !cfg.Enabled || cfg.KeepRecentTokens != 20000 || cfg.TriggerPercent != 0 {
		t.Fatalf("policy = %+v, want enabled keep 20000 derived trigger", cfg)
	}
}

func TestCompactShouldRunThroughTheCompactorAndPublishEvents(t *testing.T) {
	pool, hub := newSpawnTestPool(t)
	writeCompactionSettings(t, 1)
	ctx := context.Background()
	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	svc := pool.agents[ref.SessionID]
	store, err := svc.sessions.Ensure()
	if err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	for range 2 {
		message := protocol.Message{Role: protocol.RoleUser, Text: string(make([]byte, 4000))}
		if _, err := store.AppendMessage(&message, &sessions.MessageMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	svc.compactor.SetConfig(agent.CompactionConfig{Enabled: true, TriggerPercent: 1, KeepRecentTokens: 1})
	pool.summarizeFunc = func(_ context.Context, _, _, _ string) (string, *protocol.Usage, error) {
		return "## Goal\ncompact", nil, nil
	}
	sub, cancel := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent, SessionID: ref.SessionID, FromSeq: hub.Seq(protocol.ChannelAgent)})
	defer cancel()

	payload, err := pool.Compact(ctx, ref.SessionID, "keep the goal")

	if err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	if payload.TokensBefore == 0 || payload.Summary != "## Goal\ncompact" {
		t.Fatalf("Compact() = %+v, want tokens before and summary", payload)
	}
	seen := map[protocol.Topic]bool{}
	for len(seen) < 3 {
		select {
		case env := <-sub:
			seen[env.Topic] = true
		case <-time.After(time.Second):
			t.Fatalf("compaction events = %v, want start result end", seen)
		}
	}
	for _, topic := range []protocol.Topic{protocol.TopicCompactionStart, protocol.TopicCompactionResult, protocol.TopicCompactionEnd} {
		if !seen[topic] {
			t.Fatalf("events = %v, missing %s", seen, topic)
		}
	}
}

func TestCompactShouldFailWhenSessionHasNoStore(t *testing.T) {
	pool, _ := newSpawnTestPool(t)
	ctx := context.Background()
	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}

	_, err = pool.Compact(ctx, ref.SessionID, "")

	if err == nil {
		t.Fatal("Compact() without a store error = nil, want an error")
	}
}

func TestShouldReportDueWhenTheSessionPassesTheTriggerShare(t *testing.T) {
	pool, _ := newSpawnTestPool(t)
	writeCompactionSettings(t, 1)
	ctx := context.Background()
	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	svc := pool.agents[ref.SessionID]
	store, err := svc.sessions.Ensure()
	if err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	for range 2 {
		message := protocol.Message{Role: protocol.RoleUser, Text: string(make([]byte, 4000))}
		if _, err := store.AppendMessage(&message, &sessions.MessageMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	svc.compactor.SetConfig(agent.CompactionConfig{Enabled: true, TriggerPercent: 1, KeepRecentTokens: 1})

	if !svc.compactDue() {
		t.Fatal("compactDue() = false, want true past the trigger share")
	}
}

func TestShouldNotReportDueWhenAutomaticCompactionIsDisabled(t *testing.T) {
	pool, _ := newSpawnTestPool(t)
	writeCompactionSettings(t, 1)
	writePromptFile(t, filepath.Join(os.Getenv("HOME"), ".ox", "settings.json"), `{"defaultModel":"openai/base","compaction":{"enabled":false,"keepRecentTokens":1,"triggerPercent":1}}`)
	ctx := context.Background()
	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	svc := pool.agents[ref.SessionID]
	store, err := svc.sessions.Ensure()
	if err != nil {
		t.Fatalf("Ensure() error = %v", err)
	}
	message := protocol.Message{Role: protocol.RoleUser, Text: string(make([]byte, 4000))}
	if _, err := store.AppendMessage(&message, &sessions.MessageMeta{}); err != nil {
		t.Fatal(err)
	}

	if svc.compactDue() {
		t.Fatal("compactDue() = true, want false with compaction disabled")
	}
}

func TestShouldNotReportDueForHelperAgents(t *testing.T) {
	pool, _ := newSpawnTestPool(t)
	writeCompactionSettings(t, 1)
	ctx := context.Background()
	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	svc := pool.agents[ref.SessionID]
	svc.systemOverride = "You are a summarizer."
	svc.compactor.SetConfig(agent.CompactionConfig{Enabled: true, TriggerPercent: 1, KeepRecentTokens: 1})

	if svc.compactDue() {
		t.Fatal("compactDue() = true, want false for a helper agent")
	}
}

func writeCompactionSettings(t *testing.T, _ int) {
	t.Helper()
	home := os.Getenv("HOME")
	writePromptFile(t, filepath.Join(home, ".ox", "settings.json"), `{"defaultModel":"openai/base","compaction":{"keepRecentTokens":1,"triggerPercent":1}}`)
	writePromptFile(t, filepath.Join(home, ".ox", "models.json"), `{"providers":{"openai":{"models":{"base":{"name":"Base","maxContext":100000,"maxOutput":1000}}}}}`)
}
