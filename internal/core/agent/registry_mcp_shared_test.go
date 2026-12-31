package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sharedMCPConfig = `{"s": {"command": "/bin/true", "args": []}}`

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestShouldShareMCPManagerWhenAgentsShareCwd(t *testing.T) {
	dir := t.TempDir()
	writePromptFile(t, filepath.Join(dir, ".ox", "mcp.json"), sharedMCPConfig)
	reg := NewRegistry(RegistryDeps{Hub: nil})
	a := startAgentForMCPTest(t, reg, dir, "agent-a")
	b := startAgentForMCPTest(t, reg, dir, "agent-b")
	if a.mcpShared.Load() == nil || b.mcpShared.Load() == nil {
		t.Fatal("mcpShared is nil after startMCP")
	}
	if a.mcpShared.Load() != b.mcpShared.Load() {
		t.Fatal("agents in the same cwd got different MCP managers")
	}
	if got := len(a.mcpShared.Load().mgr.Functions()); got != 0 {
		t.Fatalf("shared manager functions = %d, want 0 before connects land", got)
	}
	reg.releaseMCPRef(a)
	reg.mu.RLock()
	_, ok := reg.mcps[dir]
	reg.mu.RUnlock()
	if !ok {
		t.Fatal("shared manager closed while the second agent still holds it")
	}
	reg.releaseMCPRef(b)
	reg.mu.RLock()
	_, ok = reg.mcps[dir]
	reg.mu.RUnlock()
	if ok {
		t.Fatal("shared manager still present after both agents released it")
	}
	reg.Close()
}

func TestShouldNotShareMCPManagerWhenAgentsHaveDifferentCwd(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()
	writePromptFile(t, filepath.Join(dirA, ".ox", "mcp.json"), sharedMCPConfig)
	writePromptFile(t, filepath.Join(dirB, ".ox", "mcp.json"), sharedMCPConfig)
	reg := NewRegistry(RegistryDeps{Hub: nil})
	a := startAgentForMCPTest(t, reg, dirA, "agent-a")
	b := startAgentForMCPTest(t, reg, dirB, "agent-b")
	if a.mcpShared.Load() == nil || b.mcpShared.Load() == nil {
		t.Fatal("mcpShared is nil after startMCP")
	}
	if a.mcpShared.Load() == b.mcpShared.Load() {
		t.Fatal("agents in different cwds share one MCP manager")
	}
	reg.Close()
}

func TestShouldRebuildEverySubscriberWhenToolsArrive(t *testing.T) {
	dir := t.TempDir()
	writePromptFile(t, filepath.Join(dir, ".ox", "mcp.json"), sharedMCPConfig)
	reg := NewRegistry(RegistryDeps{Hub: nil})
	a := startAgentForMCPTest(t, reg, dir, "agent-a")
	b := startAgentForMCPTest(t, reg, dir, "agent-b")
	deadline := time.Now().Add(10 * time.Second)
	for now := time.Now(); now.Before(deadline); {
		if hasMCPFunc(a) && hasMCPFunc(b) {
			return
		}
		time.Sleep(20 * time.Millisecond)
		now = time.Now()
	}
	t.Fatalf("subscribers missing MCP funcs: a=%v b=%v", funcNames(a), funcNames(b))
}

func startAgentForMCPTest(t *testing.T, reg *Registry, cwd, session string) *agentService {
	t.Helper()
	svc, err := reg.startAgent("", session, cwd, false, false, "", nil)
	if err != nil {
		t.Fatalf("startAgent: %v", err)
	}
	return svc
}

func hasMCPFunc(svc *agentService) bool {
	for _, n := range funcNames(svc) {
		if strings.HasPrefix(n, "mcp__") {
			return true
		}
	}
	return false
}

func funcNames(svc *agentService) []string {
	snap := svc.PromptSnapshot()
	if snap == nil {
		return nil
	}
	var names []string
	for _, fn := range snap.Functions {
		names = append(names, fn.Definition().Name)
	}
	return names
}
