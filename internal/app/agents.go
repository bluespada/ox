package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/mention"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
)

var agentLog = logger.NewScope("app/agents")

var (
	// errMissingCWD reports a fresh session request that carried no working
	// directory. The daemon never picks one.
	errMissingCWD = errors.New("app: new session needs a cwd")
	// errInvalidCWD reports a working directory that is not an absolute path.
	errInvalidCWD = errors.New("app: cwd must be an absolute path")
)

// validateCWD checks the client's working directory for a fresh session.
func validateCWD(cwd string) error {
	if strings.TrimSpace(cwd) == "" {
		return errMissingCWD
	}
	if !filepath.IsAbs(cwd) {
		return errInvalidCWD
	}
	return nil
}

const (
	// defaultIdleSweepInterval is how often the pool looks for agents with no
	// client. defaultIdleGrace is how long an agent stays alive with no
	// subscriber so a client reconnecting after a dropped stream reattaches to
	// the same agent.
	defaultIdleSweepInterval = 3 * time.Second
	defaultIdleGrace         = 6 * time.Second
)

// agentPool owns the live agents of one daemon or local run, one per session,
// keyed by session ID. Everything outside the pool addresses a session by that
// ID; there is no separate agent ID.
type agentPool struct {
	mu        sync.RWMutex
	ctx       context.Context
	hub       *transport.Hub
	rt        *runtimeService
	opts      Options
	agents    map[string]*agentService
	order     []string
	sweep     time.Duration
	idleGrace time.Duration
	done      chan struct{}
	sweepDone chan struct{}
	stopOnce  sync.Once
	// summarizeFunc is the summarizer seam tests replace; nil uses the real
	// spawned child summarizer.
	summarizeFunc func(ctx context.Context, parentID, system, prompt string) (string, *protocol.Usage, error)
	// catalog caches the stored sessions for the resume picker and watches
	// the sessions root, opened on first use.
	catalogOnce sync.Once
	catalog     *sessions.Catalog
	catalogErr  error
}

func newAgentPool(ctx context.Context, hub *transport.Hub, rt *runtimeService, opts *Options) *agentPool {
	return newAgentPoolWith(ctx, hub, rt, opts, defaultIdleSweepInterval, defaultIdleGrace)
}

func newAgentPoolWith(ctx context.Context, hub *transport.Hub, rt *runtimeService, opts *Options, sweep, idleGrace time.Duration) *agentPool {
	if ctx == nil {
		ctx = context.Background()
	}
	p := &agentPool{
		ctx:       ctx,
		hub:       hub,
		rt:        rt,
		opts:      *opts,
		agents:    map[string]*agentService{},
		sweep:     sweep,
		idleGrace: idleGrace,
		done:      make(chan struct{}),
		sweepDone: make(chan struct{}),
	}
	go p.sweepIdleAgents()
	return p
}

// NewAgent implements transport.Actions. A fresh session ID is minted when
// sessionID is empty; a fresh session takes its working directory from cwd,
// the client's cwd at launch. With resume set, sessionID must name an existing
// session (exact, prefix, or unique substring). A named session returns its
// live agent when one is in the pool, and otherwise starts one that reopens
// its stored session with the cwd stored on that session; the request cwd is
// ignored for a named session.
func (p *agentPool) NewAgent(_ context.Context, parentSessionID, sessionID, cwd string, resume, noSession bool) (protocol.AgentRef, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	noSession = noSession || p.opts.NoSession
	if resume {
		if noSession || sessionID == "" {
			return protocol.AgentRef{}, errors.New("app: resume needs a session ID")
		}
		catalog, err := p.sessionCatalog()
		if err != nil {
			return protocol.AgentRef{}, err
		}
		resolved, err := agent.NewSessionManager(agent.SessionConfig{Catalog: catalog}).Resolve(sessionID)
		if err != nil {
			return protocol.AgentRef{}, err
		}
		sessionID = resolved
	}
	fresh := sessionID == ""
	if fresh {
		if err := validateCWD(cwd); err != nil {
			return protocol.AgentRef{}, err
		}
		minted, err := sessions.NewID(time.Now(), nil)
		if err != nil {
			return protocol.AgentRef{}, err
		}
		sessionID = minted
	} else if existing := p.agents[sessionID]; existing != nil {
		return p.acquireRef(existing), nil
	}
	// The catalog is only needed for resolving a resume query; a fresh
	// session never reads it, so skip opening it on that path.
	var catalog *sessions.Catalog
	if !fresh {
		var catalogErr error
		if catalog, catalogErr = p.sessionCatalog(); catalogErr != nil {
			return protocol.AgentRef{}, catalogErr
		}
	}
	svc, err := startAgentService(p.ctx, p.hub, p.rt, agent.ID(parentSessionID), sessionID, cwd, !fresh, noSession, "", catalog)
	if err != nil {
		return protocol.AgentRef{}, err
	}
	p.agents[sessionID] = svc
	p.order = append(p.order, sessionID)
	svc.wireCompaction(p)
	p.publishLifecycle(sessionID, protocol.TopicSessionStart)
	return p.acquireRef(svc), nil
}

// Spawn implements transport.Actions: it starts a child agent under
// parentSessionID with a freshly minted session ID. An ephemeral child keeps
// its session in memory, so it never appears in the session list or survives
// a restart. The parent must be a live session in the pool.
func (p *agentPool) Spawn(_ context.Context, parentSessionID string, ephemeral bool, system string) (protocol.AgentRef, error) {
	if parentSessionID == "" {
		return protocol.AgentRef{}, errors.New("app: spawn needs a parent session ID")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	parent := p.agents[parentSessionID]
	if parent == nil {
		return protocol.AgentRef{}, errors.New("app: unknown parent session " + parentSessionID)
	}
	sessionID, err := sessions.NewID(time.Now(), nil)
	if err != nil {
		return protocol.AgentRef{}, err
	}
	catalog, err := p.sessionCatalog()
	if err != nil {
		return protocol.AgentRef{}, err
	}
	svc, err := startAgentService(p.ctx, p.hub, p.rt, agent.ID(parentSessionID), sessionID, parent.cwd, false, ephemeral, system, catalog)
	if err != nil {
		return protocol.AgentRef{}, err
	}
	p.agents[sessionID] = svc
	p.order = append(p.order, sessionID)
	svc.wireCompaction(p)
	p.publishLifecycle(sessionID, protocol.TopicSessionStart)
	return p.acquireRef(svc), nil
}

// CloseAgent implements transport.Actions: it drops the agent of sessionID from
// the pool and closes its session store. A durable session file stays on disk
// and can be resumed later; an ephemeral session is released with its agent.
func (p *agentPool) CloseAgent(_ context.Context, sessionID string) error {
	p.mu.Lock()
	svc := p.agents[sessionID]
	if svc != nil {
		delete(p.agents, sessionID)
		for i, id := range p.order {
			if id == sessionID {
				p.order = append(p.order[:i], p.order[i+1:]...)
				break
			}
		}
	}
	p.mu.Unlock()
	if svc == nil {
		return errors.New("app: unknown session " + sessionID)
	}
	p.publishLifecycle(sessionID, protocol.TopicSessionEnd)
	svc.Close()
	return nil
}

// publishLifecycle announces a session coming up or going down on its agent
// channel. The envelope carries no payload beyond the topic and the session ID
// already in the envelope, so every subscriber sees the same lifecycle event.
func (p *agentPool) publishLifecycle(sessionID string, topic protocol.Topic) {
	if p.hub == nil {
		return
	}
	envelope := (&protocol.Envelope{
		Channel:   protocol.ChannelAgent,
		SessionID: sessionID,
		Topic:     topic,
	}).Marshal(protocol.TurnEvent{Topic: topic})
	p.hub.Publish(&envelope)
}

// acquireRef builds the reference a client subscribes from: the session
// channel sequence now marks the point after the replayed transcript, so the
// hub's ring does not send already-replayed turns again. The session's saved
// selection rides along so a resumed screen shows the model and effort the
// session last used.
func (p *agentPool) acquireRef(svc *agentService) protocol.AgentRef {
	selection := svc.sessions.Selection()
	ref := protocol.AgentRef{
		SessionID: svc.session,
		Model:     selection.Model,
		Effort:    selection.Effort,
	}
	if p.hub != nil {
		ref.Seq = p.hub.Seq(protocol.ChannelAgent)
	}
	return ref
}

// Transcript implements transport.Actions: it returns the stored rows of the
// session and the status of a turn still running, so a client attaching to it
// can replay the conversation and restore its indicator.
func (p *agentPool) Transcript(_ context.Context, sessionID string) (protocol.TranscriptView, error) {
	p.mu.RLock()
	svc := p.agents[sessionID]
	p.mu.RUnlock()
	if svc == nil {
		return protocol.TranscriptView{}, errors.New("app: unknown session " + sessionID)
	}
	return svc.service.Transcript(), nil
}

// Skills implements transport.Actions: it returns the invocable skills from
// the session's current prompt snapshot, the same list the model sees.
func (p *agentPool) Skills(_ context.Context, sessionID string) ([]protocol.Skill, error) {
	p.mu.RLock()
	svc := p.agents[sessionID]
	p.mu.RUnlock()
	if svc == nil {
		return nil, errors.New("app: unknown session " + sessionID)
	}
	prompt := svc.prompts.Load()
	if prompt == nil || len(prompt.skills) == 0 {
		return nil, nil
	}
	out := make([]protocol.Skill, 0, len(prompt.skills))
	for _, skill := range prompt.skills {
		out = append(out, protocol.Skill{Name: skill.Name, Description: skill.Description})
	}
	return out, nil
}

// Mentions implements transport.Actions: it fuzzy-searches the files under the
// session's working directory for @mention completion.
func (p *agentPool) Mentions(_ context.Context, sessionID, query string, limit int) ([]protocol.MentionFile, error) {
	p.mu.RLock()
	svc := p.agents[sessionID]
	p.mu.RUnlock()
	if svc == nil {
		return nil, errors.New("app: unknown session " + sessionID)
	}
	files, err := mention.Search(svc.cwd, query, limit)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.MentionFile, 0, len(files))
	for _, file := range files {
		out = append(out, protocol.MentionFile{Path: file.Path})
	}
	return out, nil
}

// sessionCatalog returns the pool's shared session catalog, opening it on
// first use.
func (p *agentPool) sessionCatalog() (*sessions.Catalog, error) {
	p.catalogOnce.Do(func() {
		root, err := sessions.DefaultRoot()
		if err != nil {
			p.catalogErr = err
			return
		}
		p.catalog, p.catalogErr = sessions.OpenCatalog(root)
	})
	return p.catalog, p.catalogErr
}

// Sessions implements transport.Actions: it lists every stored session for
// the resume picker, newest first, with Age rendered relative to now. The
// picker filters by workspace and query itself.
func (p *agentPool) Sessions(_ context.Context, sessionID string) ([]protocol.SessionSummary, error) {
	p.mu.RLock()
	svc := p.agents[sessionID]
	p.mu.RUnlock()
	if svc == nil {
		return nil, errors.New("app: unknown session " + sessionID)
	}
	catalog, err := p.sessionCatalog()
	if err != nil {
		return nil, err
	}
	summaries, err := catalog.Search(sessions.SessionQuery{})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]protocol.SessionSummary, 0, len(summaries))
	for _, summary := range summaries {
		out = append(out, protocol.SessionSummary{
			ID:      summary.ID,
			CWD:     summary.CWD,
			Title:   summary.Title,
			Preview: summary.Preview,
			Age:     sessions.Age(summary.UpdatedAt, now),
			Entries: summary.Entries,
			Turns:   summary.Turns,
			Model:   summary.Model,
			Effort:  summary.Effort,
		})
	}
	return out, nil
}

// SetModel implements transport.Actions: it validates the session's model ref
// and effort level, saves the resolved pair on the session, publishes it on
// the session channel, and returns it. An empty model or effort falls back to
// the configured default.
func (p *agentPool) SetModel(_ context.Context, sessionID, model, effort string) (protocol.ModelPayload, error) {
	p.mu.RLock()
	svc := p.agents[sessionID]
	p.mu.RUnlock()
	if svc == nil {
		return protocol.ModelPayload{}, errors.New("app: unknown session " + sessionID)
	}
	selection, err := resolveSelection(p.rt, svc, model, effort)
	if err != nil {
		return protocol.ModelPayload{}, err
	}
	if err := svc.sessions.SetSelection(selection.Model, selection.Effort); err != nil {
		return protocol.ModelPayload{}, err
	}
	if p.hub != nil {
		message := (&protocol.Envelope{
			Channel:   protocol.ChannelAgent,
			SessionID: svc.session,
			Topic:     protocol.TopicModelChanged,
		}).Marshal(selection)
		p.hub.Publish(&message)
	}
	return selection, nil
}

// resolveSelection validates the requested model ref and effort against the
// config for the session's working directory and returns the resolved pair.
func resolveSelection(rt *runtimeService, svc *agentService, model, effort string) (protocol.ModelPayload, error) {
	effort = strings.TrimSpace(effort)
	if _, err := protocol.EffortEnabled(effort); err != nil {
		return protocol.ModelPayload{}, err
	}
	snapshot, err := config.Load(svc.cwd)
	if err != nil {
		return protocol.ModelPayload{}, err
	}
	sel, err := config.Select(snapshot, strings.TrimSpace(model), effort)
	if err != nil {
		return protocol.ModelPayload{}, err
	}
	return protocol.ModelPayload{Model: sel.ProviderID + "/" + sel.ModelID, Effort: sel.Effort}, nil
}

// Models implements transport.Actions: it lists the configured models for the
// session's working directory with the effort levels each offers. A non-empty
// model narrows the answer to that ref, so a client can filter effort levels
// for the selected model without reading configuration itself. Refs come back
// sorted so completion order is stable.
func (p *agentPool) Models(_ context.Context, sessionID, model string) ([]protocol.ModelInfo, error) {
	p.mu.RLock()
	svc := p.agents[sessionID]
	p.mu.RUnlock()
	if svc == nil {
		return nil, errors.New("app: unknown session " + sessionID)
	}
	snapshot, err := config.Load(svc.cwd)
	if err != nil {
		return nil, err
	}
	var out []protocol.ModelInfo
	if snapshot.Models == nil {
		return out, nil
	}
	for providerID, provider := range snapshot.Models.Providers {
		for modelID, entry := range provider.Models {
			ref := providerID + "/" + modelID
			if model != "" && ref != model {
				continue
			}
			out = append(out, protocol.ModelInfo{
				Ref:        ref,
				Name:       entry.Name,
				Efforts:    append([]string(nil), entry.ModelEfforts()...),
				MaxContext: entry.MaxContext,
			})
		}
	}
	if model != "" && len(out) == 0 {
		return nil, fmt.Errorf("%w: model %q not found", config.ErrInvalidModels, model)
	}
	slices.SortFunc(out, func(a, b protocol.ModelInfo) int { return strings.Compare(a.Ref, b.Ref) })
	return out, nil
}

// Reload implements transport.Actions: it rebuilds every live session's
// prompt snapshot from disk, swaps the pointer so in-flight turns keep the old
// snapshot and the next turn uses the new one, and publishes the reload topic
// on each session channel. Connections, sessions, and provider clients stay
// alive. Every snapshot is built before any session is swapped, so a failure
// leaves every session on its old snapshot.
func (p *agentPool) Reload(_ context.Context) (int, error) {
	p.mu.RLock()
	live := make([]*agentService, 0, len(p.order))
	for _, sessionID := range p.order {
		if svc := p.agents[sessionID]; svc != nil {
			live = append(live, svc)
		}
	}
	p.mu.RUnlock()

	home := userHome()
	snapshots := make([]*promptSnapshot, len(live))
	for i, svc := range live {
		prompt, err := buildPromptSnapshot(home, svc.cwd)
		if err != nil {
			return 0, err
		}
		snapshots[i] = prompt
	}
	for i, svc := range live {
		svc.prompts.Store(snapshots[i])
		if p.hub != nil {
			envelope := protocol.Envelope{
				Channel:   protocol.ChannelAgent,
				SessionID: svc.session,
				Topic:     protocol.TopicReload,
			}
			p.hub.Publish(&envelope)
		}
	}
	return len(live), nil
}

// SubmitInput implements transport.Actions: it queues the prompt on the live
// agent of sessionID and returns the accepted sequence.
func (p *agentPool) SubmitInput(_ context.Context, sessionID, text string) (uint64, error) {
	if text == "" {
		return 0, errors.New("app: empty input")
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	svc := p.agents[sessionID]
	if svc == nil {
		return 0, errors.New("app: unknown session " + sessionID)
	}
	return svc.service.Submit(text)
}

// Cancel implements transport.Actions: it stops the running turn of sessionID.
// The agent stays live, and its next turn starts from zero like any other.
func (p *agentPool) Cancel(_ context.Context, sessionID string) error {
	p.mu.RLock()
	svc := p.agents[sessionID]
	p.mu.RUnlock()
	if svc == nil {
		return errors.New("app: unknown session " + sessionID)
	}
	svc.service.Cancel()
	return nil
}

// DrainQueue implements transport.Actions: it removes the queued prompts
// behind the running turn and returns them joined, so a screen can restore
// them into its draft. The service publishes the emptied queue snapshot.
func (p *agentPool) DrainQueue(_ context.Context, sessionID string) (string, error) {
	p.mu.RLock()
	svc := p.agents[sessionID]
	p.mu.RUnlock()
	if svc == nil {
		return "", errors.New("app: unknown session " + sessionID)
	}
	return svc.service.DrainPending(), nil
}

// Compact implements transport.Actions: it runs one manual compaction of the
// session's context with the optional focus instructions. A running turn is
// canceled first and commits before the compaction starts on the same worker.
func (p *agentPool) Compact(ctx context.Context, sessionID, instructions string) (protocol.CompactionPayload, error) {
	p.mu.RLock()
	svc := p.agents[sessionID]
	p.mu.RUnlock()
	if svc == nil {
		return protocol.CompactionPayload{}, errors.New("app: unknown session " + sessionID)
	}
	result, err := svc.service.CompactTurn(ctx, instructions)
	if err != nil {
		return protocol.CompactionPayload{}, err
	}
	return protocol.CompactionPayload{
		TokensBefore: result.TokensBefore,
		TokensAfter:  result.TokensAfter,
		Summary:      result.Summary,
		DropRows:     result.DroppedRows,
	}, nil
}

// sweepIdleAgents closes agents that no client has subscribed to for
// idleGrace, so abandoned agents do not keep their sessions and memory alive.
// It runs on its own goroutine until Close.
func (p *agentPool) sweepIdleAgents() {
	defer close(p.sweepDone)
	ticker := time.NewTicker(p.sweep)
	defer ticker.Stop()
	idleSince := map[string]time.Time{}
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
// p.idleGrace ago. It snapshots the session IDs under the read lock, asks the
// hub outside any lock, and takes the write lock only to drop the idle agents,
// so neither the hub round-trip nor svc.Close blocks NewAgent or SubmitInput.
// idleSince remembers when each idle agent was first seen; only the sweeper
// goroutine touches it.
func (p *agentPool) closeIdleAgents(now time.Time, idleSince map[string]time.Time) {
	p.mu.RLock()
	ids := append([]string(nil), p.order...)
	p.mu.RUnlock()

	subscribed := make(map[string]bool, len(ids))
	for _, sessionID := range ids {
		subscribed[sessionID] = p.subscribed(sessionID)
	}

	p.mu.Lock()
	kept := make([]string, 0, len(p.order))
	var closing []*agentService
	for _, sessionID := range p.order {
		svc := p.agents[sessionID]
		if svc == nil {
			delete(idleSince, sessionID)
			continue
		}
		if busy, seen := subscribed[sessionID]; !seen || busy {
			// Busy now, or created after the snapshot and still gets a grace.
			delete(idleSince, sessionID)
			kept = append(kept, sessionID)
			continue
		}
		since, seenIdle := idleSince[sessionID]
		if !seenIdle {
			idleSince[sessionID] = now
			agentLog.Infof("session=%s idle: no subscribed client", sessionID)
			kept = append(kept, sessionID)
			continue
		}
		if now.Sub(since) < p.idleGrace {
			kept = append(kept, sessionID)
			continue
		}
		agentLog.Infof("session=%s close idle: no client for %s", sessionID, now.Sub(since).Round(time.Millisecond))
		delete(p.agents, sessionID)
		delete(idleSince, sessionID)
		closing = append(closing, svc)
	}
	p.order = kept
	p.mu.Unlock()
	for _, svc := range closing {
		p.publishLifecycle(svc.session, protocol.TopicSessionEnd)
		svc.Close()
	}
}

func (p *agentPool) subscribed(sessionID string) bool {
	if p.hub == nil {
		return false
	}
	return p.hub.Subscribers(protocol.ChannelAgent, sessionID) > 0
}

// Close stops the idle sweeper and every agent in the pool.
func (p *agentPool) Close() {
	p.stopOnce.Do(func() { close(p.done) })
	p.mu.Lock()
	services := make([]*agentService, 0, len(p.agents))
	for _, svc := range p.agents {
		services = append(services, svc)
	}
	p.agents = map[string]*agentService{}
	p.order = nil
	p.mu.Unlock()
	agentLog.Infof("close pool agents=%d", len(services))
	for _, svc := range services {
		p.publishLifecycle(svc.session, protocol.TopicSessionEnd)
		svc.Close()
	}
	if p.catalog != nil {
		p.catalog.Close()
	}
	<-p.sweepDone
}
