package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
)

var agentLog = logger.NewScope("app/agents")

const (
	// defaultIdleSweepInterval is how often the pool looks for agents with no
	// client. defaultIdleGrace is how long an agent stays alive with no
	// subscriber so a client reconnecting after a dropped stream reattaches to
	// the same agent.
	defaultIdleSweepInterval = 3 * time.Second
	defaultIdleGrace         = 6 * time.Second
)

// agentPool owns the live agents of one daemon or local run. A client acquires
// an agent through NewAgent: a fresh one by default, or the live one already
// in the pool when resuming.
type agentPool struct {
	mu        sync.RWMutex
	ctx       context.Context
	hub       *transport.Hub
	rt        *runtimeService
	opts      Options
	byID      map[agent.ID]*agentService
	order     []agent.ID
	sweep     time.Duration
	idleGrace time.Duration
	done      chan struct{}
	sweepDone chan struct{}
	stopOnce  sync.Once
}

func newAgentPool(ctx context.Context, hub *transport.Hub, rt *runtimeService, opts Options) *agentPool {
	return newAgentPoolWith(ctx, hub, rt, opts, defaultIdleSweepInterval, defaultIdleGrace)
}

func newAgentPoolWith(ctx context.Context, hub *transport.Hub, rt *runtimeService, opts Options, sweep, idleGrace time.Duration) *agentPool {
	if ctx == nil {
		ctx = context.Background()
	}
	p := &agentPool{
		ctx:       ctx,
		hub:       hub,
		rt:        rt,
		opts:      opts,
		byID:      map[agent.ID]*agentService{},
		sweep:     sweep,
		idleGrace: idleGrace,
		done:      make(chan struct{}),
		sweepDone: make(chan struct{}),
	}
	go p.sweepIdleAgents()
	return p
}

// NewAgent implements transport.Actions. A fresh agent is created unless
// resume is set and a live agent already matches sessionID or, with no
// session filter, the pool has any live agent. When resume finds none, a new
// agent is created carrying sessionID so the session store can be loaded.
func (p *agentPool) NewAgent(_ context.Context, parentID, sessionID string, resume, noSession bool) (protocol.AgentRef, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	noSession = noSession || p.opts.NoSession
	if resume {
		if existing := p.findLocked(sessionID); existing != nil {
			return p.acquireRef(existing), nil
		}
		if sessionID == "" && !noSession {
			sessionID = p.latestSessionLocked()
		}
	}
	svc, err := startAgentService(p.ctx, p.hub, p.rt, p.opts, agent.ID(parentID), sessionID, noSession)
	if err != nil {
		return protocol.AgentRef{}, err
	}
	p.byID[svc.id] = svc
	p.order = append(p.order, svc.id)
	return p.acquireRef(svc), nil
}

// acquireRef builds the reference a client subscribes from: the agent channel
// sequence now marks the point after the replayed transcript, so the hub's
// ring does not send already-replayed turns again.
func (p *agentPool) acquireRef(svc *agentService) protocol.AgentRef {
	ref := protocol.AgentRef{ID: svc.id.String(), SessionID: svc.sessionID()}
	if p.hub != nil {
		ref.Seq = p.hub.Seq(protocol.ChannelAgent)
	}
	return ref
}

// Transcript implements transport.Actions: it returns the stored rows of the
// agent's active session so a client attaching to it can replay the
// conversation.
func (p *agentPool) Transcript(_ context.Context, agentID string) ([]protocol.TranscriptItem, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	svc := p.byID[agent.ID(agentID)]
	if svc == nil {
		return nil, errors.New("app: unknown agent " + agentID)
	}
	return svc.service.Transcript(), nil
}

// latestSessionLocked returns the newest stored session ID with at least one
// turn for this working directory, or empty when none exists. A session that
// never recorded a turn, such as one from a failed first submit, is skipped so
// resume never lands on an empty conversation.
func (p *agentPool) latestSessionLocked() string {
	root, err := sessions.DefaultRoot()
	if err != nil {
		return ""
	}
	rows, err := sessions.Search(sessions.SessionQuery{Root: root, CWD: p.rt.cwd})
	if err != nil {
		return ""
	}
	for _, row := range rows {
		if row.Turns > 0 {
			return row.ID
		}
	}
	return ""
}

func (p *agentPool) findLocked(sessionID string) *agentService {
	if sessionID != "" {
		for _, id := range p.order {
			if svc := p.byID[id]; svc != nil && svc.sessionID() == sessionID {
				return svc
			}
		}
		return nil
	}
	for i := len(p.order) - 1; i >= 0; i-- {
		if svc := p.byID[p.order[i]]; svc != nil {
			return svc
		}
	}
	return nil
}

// SubmitInput implements transport.Actions: it queues the prompt on the
// addressed agent and returns the accepted sequence. A bare sessionID picks
// the agent bound to that session; empty addresses the lone agent when the
// pool has exactly one.
func (p *agentPool) SubmitInput(_ context.Context, agentID, sessionID, text string) (uint64, error) {
	if text == "" {
		return 0, errors.New("app: empty input")
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	var svc *agentService
	switch {
	case agentID != "":
		svc = p.byID[agent.ID(agentID)]
	case sessionID != "":
		for _, id := range p.order {
			if candidate := p.byID[id]; candidate.sessionID() == sessionID {
				svc = candidate
				break
			}
		}
	case len(p.order) == 1:
		svc = p.byID[p.order[0]]
	}
	if svc == nil {
		return 0, errors.New("app: unknown agent " + agentID)
	}
	return svc.service.Submit(text)
}

// sweepIdleAgents closes agents that no client has subscribed to for
// idleGrace, so abandoned agents do not keep their sessions and memory alive.
// It runs on its own goroutine until Close.
func (p *agentPool) sweepIdleAgents() {
	defer close(p.sweepDone)
	ticker := time.NewTicker(p.sweep)
	defer ticker.Stop()
	idleSince := map[agent.ID]time.Time{}
	for {
		select {
		case <-p.done:
			return
		case now := <-ticker.C:
			p.closeIdleAgents(now, idleSince)
		}
	}
}

// closeIdleAgents closes agents whose last subscriber left more than
// p.idleGrace ago. It snapshots the agent IDs under the read lock, asks the
// hub outside any lock, and takes the write lock only to drop the idle agents,
// so neither the hub round-trip nor svc.Close blocks NewAgent or SubmitInput.
// idleSince remembers when each idle agent was first seen; only the sweeper
// goroutine touches it.
func (p *agentPool) closeIdleAgents(now time.Time, idleSince map[agent.ID]time.Time) {
	p.mu.RLock()
	ids := append([]agent.ID(nil), p.order...)
	p.mu.RUnlock()

	subscribed := make(map[agent.ID]bool, len(ids))
	for _, id := range ids {
		subscribed[id] = p.subscribed(id)
	}

	p.mu.Lock()
	kept := make([]agent.ID, 0, len(p.order))
	var closing []*agentService
	for _, id := range p.order {
		svc := p.byID[id]
		if svc == nil {
			delete(idleSince, id)
			continue
		}
		if busy, seen := subscribed[id]; !seen || busy {
			// Busy now, or created after the snapshot and still gets a grace.
			delete(idleSince, id)
			kept = append(kept, id)
			continue
		}
		since, seenIdle := idleSince[id]
		if !seenIdle {
			idleSince[id] = now
			agentLog.Infof("id=%s idle: no subscribed client", id)
			kept = append(kept, id)
			continue
		}
		if now.Sub(since) < p.idleGrace {
			kept = append(kept, id)
			continue
		}
		agentLog.Infof("id=%s close idle: no client for %s", id, now.Sub(since).Round(time.Millisecond))
		delete(p.byID, id)
		delete(idleSince, id)
		closing = append(closing, svc)
	}
	p.order = kept
	p.mu.Unlock()
	for _, svc := range closing {
		svc.Close()
	}
}

func (p *agentPool) subscribed(id agent.ID) bool {
	if p.hub == nil {
		return false
	}
	return p.hub.Subscribers(protocol.ChannelAgent, id.String()) > 0
}

// Close stops the idle sweeper and every agent in the pool.
func (p *agentPool) Close() {
	p.stopOnce.Do(func() { close(p.done) })
	p.mu.Lock()
	services := make([]*agentService, 0, len(p.byID))
	for _, svc := range p.byID {
		services = append(services, svc)
	}
	p.byID = map[agent.ID]*agentService{}
	p.order = nil
	p.mu.Unlock()
	agentLog.Infof("close pool agents=%d", len(services))
	for _, svc := range services {
		svc.Close()
	}
	<-p.sweepDone
}
