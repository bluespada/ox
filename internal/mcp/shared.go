package mcp

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tools"
)

// Shared is the one MCP manager a process runs. It dials every configured
// server once, in the background, and every agent in the process draws its MCP
// tools from the published view. The manager publishes immutable views through
// an atomic pointer, so Shared carries no lock: Functions is safe on any
// goroutine, and Reload displaces the old manager instead of mutating it.
type Shared struct {
	mgr    atomic.Pointer[Manager]
	ctx    context.Context
	cwd    string
	auth   config.CredentialResolver
	writes chan writeRequest
	// onState receives the whole server list whenever the manager publishes a
	// changed view. It is written once by SetStateListener and read on the
	// batcher goroutine, so it lives behind an atomic pointer.
	onState atomic.Pointer[func([]ServerState)]
}

type writeRequest struct {
	run  func() error
	done chan error
}

// NewShared builds the shared manager for cwd and starts the connects
// off-loop. auth resolves bearer tokens, and nil leaves credentials to each
// server config. An optional onState receives the whole server list after
// every published change. It runs on a timer goroutine and must not block.
func NewShared(ctx context.Context, cwd string, auth config.CredentialResolver, onState ...func([]ServerState)) *Shared {
	if ctx == nil {
		ctx = context.Background()
	}
	s := &Shared{ctx: context.WithoutCancel(ctx), cwd: cwd, auth: auth, writes: make(chan writeRequest, 64)}
	if len(onState) > 0 && onState[0] != nil {
		s.setStateListener(onState[0])
	}
	go s.writeLoop()
	s.Reload()
	return s
}

// SetStateListener registers the sink for publish changes and immediately
// sends the current list, so a client that attaches later still gets one
// snapshot without waiting for the next transition.
func (s *Shared) SetStateListener(fn func([]ServerState)) {
	if s == nil {
		return
	}
	s.setStateListener(fn)
	if fn != nil {
		if states := s.States(); len(states) > 0 {
			fn(states)
		}
	}
}

func (s *Shared) setStateListener(fn func([]ServerState)) {
	s.onState.Store(&fn)
}

func (s *Shared) stateListener() func([]ServerState) {
	p := s.onState.Load()
	if p == nil {
		return nil
	}
	return *p
}

func (s *Shared) writeLoop() {
	for req := range s.writes {
		req.done <- req.run()
	}
}

func (s *Shared) write(run func() error) error {
	done := make(chan error, 1)
	select {
	case s.writes <- writeRequest{run: run, done: done}:
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
	select {
	case err := <-done:
		return err
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
}

// Functions returns the published MCP tools. Every agent in the process binds
// the same set.
func (s *Shared) Functions() []tools.Function {
	if s == nil {
		return nil
	}
	mgr := s.mgr.Load()
	if mgr == nil {
		return nil
	}
	return mgr.Functions()
}

// Reload reconnects every server from disk. A manager it displaces is closed,
// so a reload never leaks one, and no enabled server leaves the process with
// no manager at all.
func (s *Shared) Reload() {
	if s == nil {
		return
	}
	paths, err := config.DefaultMCPPaths(s.cwd)
	if err != nil {
		logScope.Warnf("paths cwd=%q err=%q", s.cwd, err.Error())
		s.swap(nil)
		return
	}
	res := config.LoadMCPFiles(paths)
	for _, warning := range res.Warnings {
		logScope.Warnf("load: %s", warning)
	}
	for _, sk := range res.Skipped {
		logScope.Warnf("skip server=%q reason=%q source=%q", sk.Name, sk.Reason, sk.Source)
	}
	if len(res.Servers) == 0 {
		logScope.Debugf("no servers cwd=%q", s.cwd)
		s.swap(nil)
		return
	}
	logScope.Infof("shared start cwd=%q servers=%d layers=%d", s.cwd, len(res.Enabled()), len(paths))
	// The listener is read per publish, not captured here: the app wires the
	// sink after NewShared has already started the first manager.
	onState := func(states []ServerState) {
		if fn := s.stateListener(); fn != nil {
			fn(states)
		}
	}
	mgr := NewManager(Options{Auth: s.authResolver(), Cwd: s.cwd, OnState: onState})
	s.swap(mgr)
	mgr.Start(s.ctx, res)
}

// States reports one entry per configured server, or nil when no manager runs.
func (s *Shared) States() []ServerState {
	if s == nil {
		return nil
	}
	mgr := s.mgr.Load()
	if mgr == nil {
		return nil
	}
	return mgr.States()
}

// ServerSummaries reports one entry per configured server in the wire shape
// the actions RPC returns.
func (s *Shared) ServerSummaries() []protocol.MCPServerSummary {
	return Summaries(s.States())
}

// Summaries converts published server states into the wire shape a client
// renders. It is pure, so both the pull RPC and the push event share it.
func Summaries(states []ServerState) []protocol.MCPServerSummary {
	if len(states) == 0 {
		return nil
	}
	out := make([]protocol.MCPServerSummary, 0, len(states))
	for i := range states {
		st := &states[i]
		out = append(out, protocol.MCPServerSummary{
			Name:          st.Name,
			Status:        string(st.Status),
			ToolCount:     st.ToolCount,
			Error:         st.Err,
			Target:        st.Target,
			File:          st.File,
			Protocol:      st.Protocol,
			HasResources:  st.HasResources,
			AuthMethod:    string(st.Auth.Method),
			SignedIn:      st.Auth.SignedIn,
			AuthSource:    st.Auth.Source,
			AuthScope:     st.Auth.Scope,
			Transport:     string(st.Config.Transport),
			Scope:         string(st.Config.Scope),
			Description:   st.Config.Description,
			Enabled:       st.Config.Enabled,
			DeferredAll:   st.Config.DeferredAll,
			Tools:         toolSummariesFor(st),
			DeferredTools: copyDeferredTools(*st),
			AuthURL:       st.AuthURL,
		})
	}
	return out
}

func toolSummariesFor(st *ServerState) []protocol.MCPToolSummary {
	if len(st.Tools) == 0 {
		return nil
	}
	out := make([]protocol.MCPToolSummary, len(st.Tools))
	for i, tool := range st.Tools {
		out[i] = protocol.MCPToolSummary{Name: tool.Name, Description: tool.Description, Deferred: tool.Deferred}
	}
	return out
}

func copyDeferredTools(st ServerState) map[string]bool {
	if len(st.Config.DeferredTools) == 0 {
		return nil
	}
	out := make(map[string]bool, len(st.Config.DeferredTools))
	for k, v := range st.Config.DeferredTools {
		out[k] = v
	}
	return out
}

// Reconnect dials one server again.
func (s *Shared) Reconnect(name string) {
	if mgr := s.manager(); mgr != nil {
		mgr.Reconnect(name)
	}
}

// SetEnabled persists the flag to the server's mcp.json, then applies it.
func (s *Shared) SetEnabled(name string, on bool) error {
	if s == nil {
		return fmt.Errorf("mcp: not configured")
	}
	path, ok := s.serverFile(name)
	if !ok {
		return fmt.Errorf("mcp: unknown server %q", name)
	}
	if err := s.write(func() error { return config.SetMCPEnabled(path, name, on) }); err != nil {
		return err
	}
	if mgr := s.manager(); mgr != nil {
		mgr.SetEnabled(name, on)
	}
	return nil
}

// SetDeferred persists the flag to the server's mcp.json, then applies it.
func (s *Shared) SetDeferred(name, tool string, deferred bool) error {
	if s == nil {
		return fmt.Errorf("mcp: not configured")
	}
	st, ok := s.serverState(name)
	if !ok {
		return fmt.Errorf("mcp: unknown server %q", name)
	}
	path := st.File
	all := deferred
	overrides := map[string]bool(nil)
	if tool == "" {
		if !st.Config.HasDeferred && !deferred {
			all = false
		}
	} else {
		overrides = copyDeferredTools(st)
		if overrides == nil {
			overrides = map[string]bool{}
		}
		overrides[tool] = deferred
		all = st.Config.DeferredAll
		if !st.Config.HasDeferred {
			all = true
		}
	}
	if err := s.write(func() error { return config.SetMCPDeferred(path, name, all, overrides) }); err != nil {
		return err
	}
	if mgr := s.manager(); mgr != nil {
		mgr.SetDeferred(name, tool, deferred)
	}
	return nil
}

func (s *Shared) serverFile(name string) (string, bool) {
	st, ok := s.serverState(name)
	return st.File, ok
}

func (s *Shared) serverState(name string) (ServerState, bool) {
	for _, st := range s.States() {
		if st.Name == name {
			return st, true
		}
	}
	return ServerState{}, false
}

func (s *Shared) manager() *Manager {
	if s == nil {
		return nil
	}
	return s.mgr.Load()
}

func (s *Shared) swap(mgr *Manager) {
	for {
		old := s.mgr.Load()
		if s.mgr.CompareAndSwap(old, mgr) {
			if old != nil {
				old.Close()
			}
			return
		}
	}
}

// Close stops the manager and every server it dialed.
func (s *Shared) Close() {
	if s == nil {
		return
	}
	s.swap(nil)
}

func (s *Shared) authResolver() AuthResolver {
	if s == nil || s.auth == nil {
		return nil
	}
	if a, ok := s.auth.(AuthResolver); ok {
		return a
	}
	return nil
}
