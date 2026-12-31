package agent

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
)

func TestShouldSwapAgentPromptSnapshotAndPublishOnReload(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	cwd := t.TempDir()
	writePromptFile(t, filepath.Join(cwd, ".agents", "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: alpha skill\n---\nbody")

	hub := transport.New()
	defer hub.Close()
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()
	ref, err := pool.NewAgent(ctx, "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	svc := pool.agents[ref.SessionID]
	before := waitForSnapshot(t, svc)
	if before == nil || len(before.Skills) != 1 || before.Skills[0].Name != "alpha" {
		t.Fatalf("initial snapshot skills = %+v, want alpha", before)
	}
	stream, unsubscribe := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent, SessionID: ref.SessionID, FromSeq: hub.Seq(protocol.ChannelAgent)})
	defer unsubscribe()

	writePromptFile(t, filepath.Join(cwd, ".agents", "skills", "beta", "SKILL.md"),
		"---\nname: beta\ndescription: beta skill\n---\nbody")
	agents, err := pool.Reload(ctx)
	if err != nil {
		t.Fatalf("Reload() error = %v", err)
	}
	if agents != 1 {
		t.Fatalf("Reload() agents = %d, want 1", agents)
	}
	select {
	case ev := <-stream:
		if ev.Topic != protocol.TopicReload {
			t.Fatalf("event topic = %q, want %q", ev.Topic, protocol.TopicReload)
		}
	case <-time.After(time.Second):
		t.Fatal("Reload() published no event to the agent channel")
	}
	after := svc.PromptSnapshot()
	if after == before {
		t.Fatal("Reload() kept the old snapshot pointer")
	}
	if len(after.Skills) != 2 || after.Skills[1].Name != "beta" {
		t.Fatalf("reloaded skills = %+v, want alpha and beta", after.Skills)
	}
	if len(before.Skills) != 1 {
		t.Fatalf("old snapshot skills = %+v, want the old snapshot untouched", before.Skills)
	}
}
