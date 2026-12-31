package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/system_prompt"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
)

func writeRegistryFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newTestRegistry(t *testing.T) (*Registry, *transport.Hub) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	hub := transport.New()
	t.Cleanup(hub.Close)
	reg := NewRegistry(RegistryDeps{
		Ctx:       context.Background(),
		Hub:       hub,
		NoSession: true,
	})
	t.Cleanup(reg.Close)
	return reg, hub
}

func TestShouldSpawnAgentWithoutBlockingOnPromptSnapshot(t *testing.T) {
	reg, _ := newTestRegistry(t)
	cwd := t.TempDir()
	writeRegistryFile(t, filepath.Join(cwd, ".agents", "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: alpha skill\n---\nbody")

	start := time.Now()
	ref, err := reg.NewAgent(context.Background(), "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("NewAgent took %s, want non-blocking spawn", elapsed)
	}
	if ref.SessionID == "" {
		t.Fatal("ref SessionID empty, want minted session")
	}

	// The snapshot must still arrive for the first turn.
	svc := reg.agents[ref.SessionID]
	if svc == nil {
		t.Fatal("agent not registered")
	}
	deadline := time.Now().Add(2 * time.Second)
	for svc.PromptSnapshot() == nil && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if svc.PromptSnapshot() == nil {
		t.Fatal("prompt snapshot never arrived after spawn")
	}
	if svc.PromptSnapshot().CWD != cwd {
		t.Fatalf("snapshot CWD = %q, want %q", svc.PromptSnapshot().CWD, cwd)
	}
}

func TestShouldRejectFreshAgentWithoutCWD(t *testing.T) {
	reg, _ := newTestRegistry(t)
	_, err := reg.NewAgent(context.Background(), "", "", "", false, false)
	if err == nil {
		t.Fatal("NewAgent(empty cwd) error = nil, want error")
	}
}

func TestShouldReuseLiveAgentOnSameSessionID(t *testing.T) {
	reg, _ := newTestRegistry(t)
	cwd := t.TempDir()
	first, err := reg.NewAgent(context.Background(), "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent(first) error = %v", err)
	}
	second, err := reg.NewAgent(context.Background(), "", first.SessionID, "", false, false)
	if err != nil {
		t.Fatalf("NewAgent(second) error = %v", err)
	}
	if second.SessionID != first.SessionID {
		t.Fatalf("second SessionID = %q, want %q", second.SessionID, first.SessionID)
	}
}

func TestShouldPublishLifecycleOnSpawnAndClose(t *testing.T) {
	reg, hub := newTestRegistry(t)
	stream, cancel := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent})
	defer cancel()
	ref, err := reg.NewAgent(context.Background(), "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	select {
	case ev := <-stream:
		if ev.Topic != protocol.TopicSessionStart || ev.SessionID != ref.SessionID {
			t.Fatalf("event = %q/%q, want session start for %q", ev.Topic, ev.SessionID, ref.SessionID)
		}
	case <-time.After(time.Second):
		t.Fatal("no session start event")
	}
	if err := reg.CloseAgent(context.Background(), ref.SessionID); err != nil {
		t.Fatalf("CloseAgent() error = %v", err)
	}
	select {
	case ev := <-stream:
		if ev.Topic != protocol.TopicSessionEnd {
			t.Fatalf("event topic = %q, want session end", ev.Topic)
		}
	case <-time.After(time.Second):
		t.Fatal("no session end event")
	}
}

func TestShouldReloadSwapSnapshotsAtomically(t *testing.T) {
	reg, _ := newTestRegistry(t)
	cwd := t.TempDir()
	writeRegistryFile(t, filepath.Join(cwd, "AGENTS.md"), "v1")
	ref, err := reg.NewAgent(context.Background(), "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	svc := reg.agents[ref.SessionID]
	deadline := time.Now().Add(2 * time.Second)
	for svc.PromptSnapshot() == nil && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	before := svc.PromptSnapshot()
	if before == nil {
		t.Fatal("snapshot nil before reload")
	}
	writeRegistryFile(t, filepath.Join(cwd, "AGENTS.md"), "v2")
	n, err := reg.Reload(context.Background())
	if err != nil {
		t.Fatalf("Reload() error = %v", err)
	}
	if n != 1 {
		t.Fatalf("Reload() = %d, want 1", n)
	}
	after := svc.PromptSnapshot()
	if after == before {
		t.Fatal("snapshot pointer unchanged after reload")
	}
	if len(after.Project) != 1 || after.Project[0].Body != "v2" {
		t.Fatalf("after reload project = %+v, want v2", after.Project)
	}
	_ = system_prompt.UserHome
}
