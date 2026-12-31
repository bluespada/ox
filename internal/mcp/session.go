package mcp

import (
	"context"
	"fmt"
	"sync/atomic"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bluespada/ox/internal/config"
)

// openPromise is one dial in flight; concurrent callers wait on done instead
// of dialing again.
type openPromise struct {
	done chan struct{}
	sess *sdkmcp.ClientSession
	err  error
}

type serverSlot struct {
	opening atomic.Pointer[openPromise]
}

// Acquire returns the server's live session, dialing it when none is open.
func (m *Manager) Acquire(ctx context.Context, name string) (*sdkmcp.ClientSession, error) {
	v := m.view.Load()
	if v == nil {
		return nil, fmt.Errorf("mcp: server %q: manager not started", name)
	}
	slot := v.slots[name]
	cfg, known := v.cfgs[name]
	if slot == nil || !known {
		return nil, fmt.Errorf("mcp: unknown server %q", name)
	}
	_ = cfg
	if m.isDisabled(name) {
		return nil, fmt.Errorf("mcp: server %q is disabled", name)
	}
	if s := m.liveSession(name); s != nil {
		return s, nil
	}
	p := slot.opening.Load()
	if p == nil {
		fresh := &openPromise{done: make(chan struct{})}
		if slot.opening.CompareAndSwap(nil, fresh) {
			p = fresh
			go m.openForCall(cfg, v.attempts[name], p, slot)
		} else {
			p = slot.opening.Load()
		}
	}
	select {
	case <-p.done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if p.err != nil {
		return nil, p.err
	}
	return p.sess, nil
}

func (m *Manager) isDisabled(name string) bool {
	v := m.view.Load()
	if v == nil {
		return false
	}
	for i := range v.states {
		if v.states[i].Name == name {
			return v.states[i].Status == StatusDisabled
		}
	}
	return false
}

// acquireFor resolves the session a tool call uses: the live one when the
// published view has it, otherwise a fresh dial through Acquire.
func (m *Manager) acquireFor(name string) func(context.Context) (*sdkmcp.ClientSession, error) {
	return func(ctx context.Context) (*sdkmcp.ClientSession, error) {
		if s := m.liveSession(name); s != nil {
			return s, nil
		}
		return m.Acquire(ctx, name)
	}
}

func (m *Manager) liveSession(name string) *sdkmcp.ClientSession {
	v := m.view.Load()
	if v == nil {
		return nil
	}
	return v.sessions[name]
}

// openForCall dials one server off the collector and reports the result.
func (m *Manager) openForCall(cfg config.MCPServer, attempt uint64, p *openPromise, slot *serverSlot) { //nolint:gocritic // the config is copied once per dial
	defer slot.opening.Store(nil)
	defer close(p.done)
	headers, err := m.resolveHeaders(&cfg)
	if err != nil {
		p.err = err
		m.arrive(&arrival{kind: arrivalConnect, cfg: cfg, attempt: attempt, reason: m.opts.Redactor.Text(err.Error()), status: statusForErr(err)})
		return
	}
	pair, err := m.opts.Connector(m.ctx, &cfg, headers, func() {
		m.arrive(&arrival{kind: arrivalTools, cfg: cfg, attempt: attempt})
	})
	if err != nil {
		p.err = err
		m.arrive(&arrival{kind: arrivalConnect, cfg: cfg, attempt: attempt, reason: m.opts.Redactor.Text(err.Error()), status: statusForErr(err)})
		return
	}
	fns, resources, err := listTools(m.ctx, &cfg, pair.Session, m.acquireFor(cfg.Name), m.opts.Redactor)
	if err != nil {
		_ = pair.Session.Close()
		p.err = err
		m.arrive(&arrival{kind: arrivalConnect, cfg: cfg, attempt: attempt, reason: m.opts.Redactor.Text(err.Error()), status: statusForErr(err)})
		return
	}
	p.sess = pair.Session
	m.arrive(&arrival{kind: arrivalConnect, cfg: cfg, attempt: attempt, session: pair.Session, tools: fns, hasResources: resources, status: StatusConnected})
	go m.watchSession(cfg.Name, pair.Session, attempt)
}
