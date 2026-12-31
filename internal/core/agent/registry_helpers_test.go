package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/system_prompt"
	"github.com/bluespada/ox/internal/protocol"
	oxruntime "github.com/bluespada/ox/internal/runtime"
	"github.com/bluespada/ox/internal/transport"
)

func writePromptFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newTestManager() *oxruntime.Manager { return oxruntime.NewManager(2) }

func newTestRegistryPool(ctx context.Context, hub *transport.Hub, mgr *oxruntime.Manager, deps *RegistryDeps) *Registry {
	d := RegistryDeps{Ctx: ctx, Hub: hub, Manager: mgr}
	if deps != nil {
		d.NoSession = deps.NoSession
		d.Summarize = deps.Summarize
	}
	return NewRegistry(d)
}

func newTestRegistryWith(ctx context.Context, hub *transport.Hub, mgr *oxruntime.Manager, deps *RegistryDeps, sweep, grace time.Duration) *Registry {
	d := RegistryDeps{Ctx: ctx, Hub: hub, Manager: mgr, IdleSweep: sweep, IdleGrace: grace}
	if deps != nil {
		d.NoSession = deps.NoSession
		d.Summarize = deps.Summarize
	}
	return NewRegistry(d)
}

func compactionPolicyForTest(t *testing.T, svc *agentService) CompactionConfig {
	t.Helper()
	snapshot, err := config.Load(svc.cwd)
	if err != nil {
		t.Fatalf("config.Load() error = %v", err)
	}
	return CompactionPolicy(snapshot, svc.sessions.Selection())
}

var _ = protocol.TopicSessionStart

func waitForSnapshot(t *testing.T, svc *agentService) *system_prompt.Snapshot {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for svc.PromptSnapshot() == nil && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if svc.PromptSnapshot() == nil {
		t.Fatal("prompt snapshot never arrived")
	}
	return svc.PromptSnapshot()
}
