package mcp

import (
	"context"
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
	mgr  atomic.Pointer[Manager]
	ctx  context.Context
	cwd  string
	auth config.CredentialResolver
}

// NewShared builds the shared manager for cwd and starts the connects
// off-loop. auth resolves bearer tokens; nil leaves credentials to each
// server config.
func NewShared(ctx context.Context, cwd string, auth config.CredentialResolver) *Shared {
	if ctx == nil {
		ctx = context.Background()
	}
	s := &Shared{ctx: context.WithoutCancel(ctx), cwd: cwd, auth: auth}
	s.Reload()
	return s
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
	if len(res.Enabled()) == 0 {
		logScope.Debugf("no enabled servers cwd=%q", s.cwd)
		s.swap(nil)
		return
	}
	logScope.Infof("shared start cwd=%q servers=%d layers=%d", s.cwd, len(res.Enabled()), len(paths))
	mgr := NewManager(Options{Auth: s.authResolver(), Cwd: s.cwd})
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
	states := s.States()
	if len(states) == 0 {
		return nil
	}
	out := make([]protocol.MCPServerSummary, 0, len(states))
	for i := range states {
		st := &states[i]
		out = append(out, protocol.MCPServerSummary{
			Name:         st.Name,
			Status:       string(st.Status),
			ToolCount:    st.ToolCount,
			Error:        st.Err,
			Target:       st.Target,
			File:         st.File,
			Protocol:     st.Protocol,
			HasResources: st.HasResources,
			AuthMethod:   string(st.Auth.Method),
			SignedIn:     st.Auth.SignedIn,
			AuthSource:   st.Auth.Source,
			AuthScope:    st.Auth.Scope,
			Transport:    string(st.Config.Transport),
			Scope:        string(st.Config.Scope),
			Description:  st.Config.Description,
			Enabled:      st.Config.Enabled,
			DeferredAll:  st.Config.DeferredAll,
		})
	}
	return out
}

// Reconnect dials one server again.
func (s *Shared) Reconnect(name string) {
	if mgr := s.manager(); mgr != nil {
		mgr.Reconnect(name)
	}
}

// SetEnabled turns one server on or off.
func (s *Shared) SetEnabled(name string, on bool) {
	if mgr := s.manager(); mgr != nil {
		mgr.SetEnabled(name, on)
	}
}

// SetDeferred sets whether one tool of one server is deferred.
func (s *Shared) SetDeferred(name, tool string, deferred bool) {
	if mgr := s.manager(); mgr != nil {
		mgr.SetDeferred(name, tool, deferred)
	}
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
