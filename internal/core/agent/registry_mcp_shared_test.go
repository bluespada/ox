package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/system_prompt"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

// fakeMCP stands in for the daemon-wide MCP source the app injects.
type fakeMCP struct {
	fns         []tools.Function
	reloads     int
	states      []protocol.MCPServerSummary
	reconnected string
	enabled     bool
	setEnabled  string
	removed     string
	added       protocol.MCPAddSpec
	tokenFor    string
	token       string
	signIn      string
	err         error
}

func (f *fakeMCP) Functions() []tools.Function                  { return f.fns }
func (f *fakeMCP) Reload()                                      { f.reloads++ }
func (f *fakeMCP) ServerSummaries() []protocol.MCPServerSummary { return f.states }
func (f *fakeMCP) Reconnect(name string)                        { f.reconnected = name }
func (f *fakeMCP) SetEnabled(name string, on bool) error {
	f.setEnabled, f.enabled = name, on
	return f.err
}
func (f *fakeMCP) SetDeferred(name, tool string, deferred bool) error { return f.err }
func (f *fakeMCP) Remove(name string) error                           { f.removed = name; return f.err }
func (f *fakeMCP) Add(spec protocol.MCPAddSpec) error                 { f.added = spec; return f.err }
func (f *fakeMCP) SetToken(name, token string) error                  { f.tokenFor, f.token = name, token; return f.err }
func (f *fakeMCP) StartSignIn(name string) error                      { f.signIn = name; return f.err }

func TestShouldReportDaemonMCPServersWhenAsked(t *testing.T) {
	dir := t.TempDir()
	mcp := &fakeMCP{states: []protocol.MCPServerSummary{{Name: "docs", Status: "connected", ToolCount: 2}}}
	reg := newMCPTestRegistry(t, mcp)
	t.Cleanup(reg.Close)
	ref, err := reg.NewAgent(context.Background(), "", "", dir, false, true)
	if err != nil {
		t.Fatalf("NewAgent: %v", err)
	}

	got, err := reg.MCP(context.Background(), ref.SessionID)
	if err != nil {
		t.Fatalf("MCP: %v", err)
	}
	if len(got) != 1 || got[0].Name != "docs" || got[0].ToolCount != 2 {
		t.Fatalf("summaries = %+v", got)
	}
}

func TestShouldRejectMCPWhenSessionIsUnknown(t *testing.T) {
	reg := newMCPTestRegistry(t, &fakeMCP{})
	t.Cleanup(reg.Close)
	if _, err := reg.MCP(context.Background(), "nope"); err == nil {
		t.Fatal("want an error for an unknown session")
	}
}

func TestShouldForwardMCPActionToTheSharedSource(t *testing.T) {
	dir := t.TempDir()
	mcp := &fakeMCP{}
	reg := newMCPTestRegistry(t, mcp)
	t.Cleanup(reg.Close)
	ref, err := reg.NewAgent(context.Background(), "", "", dir, false, true)
	if err != nil {
		t.Fatalf("NewAgent: %v", err)
	}

	if err := reg.MCPAction(context.Background(), ref.SessionID, "docs", protocol.MCPActionReconnect, "", false); err != nil {
		t.Fatalf("MCPAction: %v", err)
	}
	if mcp.reconnected != "docs" {
		t.Fatalf("reconnected = %q, want docs", mcp.reconnected)
	}
}

func TestShouldRejectUnknownMCPAction(t *testing.T) {
	dir := t.TempDir()
	reg := newMCPTestRegistry(t, &fakeMCP{})
	t.Cleanup(reg.Close)
	ref, err := reg.NewAgent(context.Background(), "", "", dir, false, true)
	if err != nil {
		t.Fatalf("NewAgent: %v", err)
	}

	err = reg.MCPAction(context.Background(), ref.SessionID, "docs", "explode", "", false)
	if err == nil {
		t.Fatal("want an error for an unknown action")
	}
}

type fakeMCPFunction struct{ name string }

func (f fakeMCPFunction) Definition() tools.FunctionDefinition {
	return tools.FunctionDefinition{Name: f.name, Description: "fake mcp tool"}
}
func (f fakeMCPFunction) Call(context.Context, json.RawMessage) (any, error) { return "", nil }

func newMCPTestRegistry(t *testing.T, mcp MCP) *Registry {
	t.Helper()
	return NewRegistry(RegistryDeps{Hub: nil, NoSession: true, MCP: mcp})
}

// TestShouldShareOneMCPToolSetAcrossAgents guards the single daemon instance:
// agents in different cwds read the same source and neither pays for its own.
func TestShouldShareOneMCPToolSetAcrossAgents(t *testing.T) {
	dirA, dirB := t.TempDir(), t.TempDir()
	mcp := &fakeMCP{fns: []tools.Function{fakeMCPFunction{name: "mcp__s__ping"}}}
	reg := newMCPTestRegistry(t, mcp)
	t.Cleanup(reg.Close)

	a := startAgentForMCPTest(t, reg, dirA, "agent-a")
	b := startAgentForMCPTest(t, reg, dirB, "agent-b")
	for _, svc := range []*agentService{a, b} {
		merged := reg.withMCP(waitForSnapshot(t, svc))
		if !hasMCPFunc(merged) {
			t.Fatalf("session %s missing shared MCP tools", svc.session)
		}
	}
}

// TestShouldNotBlockNewAgentWithSharedMCP guards the deadlock that killed the
// daemon: NewAgent held the registry lock while the MCP path took it again.
func TestShouldNotBlockNewAgentWithSharedMCP(t *testing.T) {
	dir := t.TempDir()
	writePromptFile(t, filepath.Join(dir, ".ox", "mcp.json"), `{"s": {"command": "/bin/true", "args": []}}`)
	mcp := &fakeMCP{fns: []tools.Function{fakeMCPFunction{name: "mcp__s__ping"}}}
	reg := newMCPTestRegistry(t, mcp)
	t.Cleanup(reg.Close)

	done := make(chan error, 1)
	go func() {
		_, err := reg.NewAgent(context.Background(), "", "", dir, false, true)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("NewAgent: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("NewAgent blocked with a shared MCP source")
	}
}

// TestShouldReloadDaemonMCPOnce guards that /reload restarts the one manager
// once, not once per live session.
func TestShouldReloadDaemonMCPOnce(t *testing.T) {
	dir := t.TempDir()
	mcp := &fakeMCP{}
	reg := newMCPTestRegistry(t, mcp)
	t.Cleanup(reg.Close)
	startAgentForMCPTest(t, reg, dir, "agent-a")
	startAgentForMCPTest(t, reg, dir, "agent-b")

	if _, err := reg.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if mcp.reloads != 1 {
		t.Fatalf("mcp reloads = %d, want 1", mcp.reloads)
	}
}

func startAgentForMCPTest(t *testing.T, reg *Registry, cwd, session string) *agentService {
	t.Helper()
	svc, err := reg.startAgent("", session, cwd, false, false, "", nil)
	if err != nil {
		t.Fatalf("startAgent: %v", err)
	}
	return svc
}

func hasMCPFunc(snap *system_prompt.Snapshot) bool {
	if snap == nil {
		return false
	}
	for _, fn := range snap.Functions {
		if strings.HasPrefix(fn.Definition().Name, "mcp__") {
			return true
		}
	}
	return false
}
