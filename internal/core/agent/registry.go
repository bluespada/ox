package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bluespada/ox/internal/auth"
	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/core/system_prompt"
	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/mention"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/providers"
	oxruntime "github.com/bluespada/ox/internal/runtime"
	"github.com/bluespada/ox/internal/tools"
)

var registryLog = logger.NewScope("agent/registry")

// Hub is the transport seam the registry publishes to and subscribes from.
// The app adapts its transport hub to this interface; core/agent never
// imports transport.
type Hub interface {
	Publish(env *protocol.Envelope) uint64
	Seq(channel protocol.Channel) uint64
	Subscribe(req protocol.SubscribeRequest) (<-chan protocol.Envelope, func())
	Subscribers(channel protocol.Channel, sessionID string) int
}

// MCP is the daemon-wide MCP tool source. One instance serves every agent in
// the process; the registry never starts or owns it.
type MCP interface {
	// Functions returns the published MCP tool set.
	Functions() []tools.Function
	// Reload reconnects the servers from disk.
	Reload()
	// ServerSummaries reports one entry per configured server.
	ServerSummaries() []protocol.MCPServerSummary
	// Reconnect dials one server again.
	Reconnect(name string)
	// SetEnabled turns one server on or off.
	SetEnabled(name string, on bool) error
	// SetDeferred sets whether a tool of one server is deferred.
	SetDeferred(name, tool string, deferred bool) error
	Remove(name string) error
	Add(spec protocol.MCPAddSpec) error
	SetToken(name, token string) error
	StartSignIn(name string) error
}

// RegistryDeps wires one Registry.
type RegistryDeps struct {
	Ctx context.Context
	Hub Hub
	// MCP is the daemon's shared MCP tool source. Nil leaves agents without
	// MCP tools.
	MCP       MCP
	NoSession bool
	// Manager is the codemode slot manager every turn borrows from. Nil
	// creates a default one owned by the registry.
	Manager *oxruntime.Manager
	// IdleSweep and IdleGrace override the sweep cadence; zero uses the
	// defaults.
	IdleSweep time.Duration
	IdleGrace time.Duration
	// Summarize replaces the spawned-child summarizer; nil uses the real one.
	Summarize func(ctx context.Context, parentID, system, prompt string) (string, *protocol.Usage, error)
	// Auth is the credential resolver every turn resolves through. Nil
	// builds the production keyring/env/file resolver.
	Auth config.CredentialResolver
}

const (
	defaultIdleSweepInterval = 3 * time.Second
	defaultIdleGrace         = 6 * time.Second
)

var errCompactionUnavailable = errors.New("agent: compaction needs a session")

// agentService is the live agent of one session: its ID is the session ID, so
// the registry, the event channel, and the unary actions all address it by
// that one value. The session store is created on the first turn or first
// selection, seeded with the same ID, so merely attaching leaves nothing on
// disk. The session's model and effort live in the session manager, not here.
type agentService struct {
	session        string
	cwd            string
	sessions       *SessionManager
	hub            Hub
	service        *Service
	prompts        atomic.Pointer[system_prompt.Snapshot]
	ready          chan struct{}
	readyOnce      sync.Once
	cancel         context.CancelFunc
	closeOne       sync.Once
	systemOverride string
	registry       *Registry
	compactor      *Compactor
}

// PromptSnapshot returns the current prompt snapshot, or nil while the
// initial build is still running.
func (s *agentService) PromptSnapshot() *system_prompt.Snapshot {
	return s.prompts.Load()
}

func (s *agentService) markReady() {
	s.readyOnce.Do(func() { close(s.ready) })
}

// awaitPrompt waits for the initial snapshot the first turn needs.
func (s *agentService) awaitPrompt(ctx context.Context) *system_prompt.Snapshot {
	if snap := s.prompts.Load(); snap != nil {
		return snap
	}
	select {
	case <-s.ready:
	case <-ctx.Done():
		return s.prompts.Load()
	}
	return s.prompts.Load()
}

// Registry owns the live agents of one daemon or local run, one per session,
// keyed by session ID. Everything outside the registry addresses a session by
// that ID; there is no separate agent ID.
type Registry struct {
	mu        sync.RWMutex
	ctx       context.Context
	hub       Hub
	manager   *oxruntime.Manager
	ownsMgr   bool
	noSession bool
	agents    map[string]*agentService
	order     []string
	mcp       MCP
	sweep     time.Duration
	idleGrace time.Duration
	done      chan struct{}
	sweepDone chan struct{}
	stopOnce  sync.Once
	// summarizeFunc is the summarizer seam tests replace; nil uses the real
	// spawned child summarizer.
	summarizeFunc func(ctx context.Context, parentID, system, prompt string) (string, *protocol.Usage, error)
	auth          config.CredentialResolver
	// catalog caches the stored sessions for the resume picker and watches
	// the session root, opened on first use.
	catalogOnce sync.Once
	catalog     *sessions.Catalog
	catalogErr  error
}

// NewRegistry builds a registry and starts its idle sweeper.
func NewRegistry(deps RegistryDeps) *Registry {
	ctx := deps.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	sweep := deps.IdleSweep
	if sweep == 0 {
		sweep = defaultIdleSweepInterval
	}
	grace := deps.IdleGrace
	if grace == 0 {
		grace = defaultIdleGrace
	}
	mgr := deps.Manager
	owns := mgr == nil
	if owns {
		mgr = oxruntime.NewManager(0)
	}
	r := &Registry{
		ctx:           ctx,
		hub:           deps.Hub,
		manager:       mgr,
		ownsMgr:       owns,
		noSession:     deps.NoSession,
		mcp:           deps.MCP,
		agents:        map[string]*agentService{},
		sweep:         sweep,
		idleGrace:     grace,
		done:          make(chan struct{}),
		sweepDone:     make(chan struct{}),
		summarizeFunc: deps.Summarize,
		auth:          deps.Auth,
	}
	if r.auth == nil {
		r.auth = auth.DefaultResolver()
	}
	go r.sweepIdleAgents()
	return r
}

// NewAgent a fresh session ID is minted when sessionID is empty; a fresh
// session takes its working directory from cwd, the client's cwd at launch.
// With resume set, sessionID must name an existing session (exact, prefix, or
// unique substring). A named session returns its live agent when one is in
// the registry, and otherwise starts one that reopens its stored session with
// the cwd stored on that session; the request cwd is ignored for a named
// session. The prompt snapshot builds off-loop; NewAgent does not wait for it.
func (r *Registry) NewAgent(_ context.Context, parentSessionID, sessionID, cwd string, resume, noSession bool) (protocol.AgentRef, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	noSession = noSession || r.noSession
	if resume {
		if noSession || sessionID == "" {
			return protocol.AgentRef{}, errors.New("agent: resume needs a session ID")
		}
		catalog, err := r.sessionCatalog()
		if err != nil {
			return protocol.AgentRef{}, err
		}
		resolved, err := NewSessionManager(SessionConfig{Catalog: catalog}).Resolve(sessionID)
		if err != nil {
			return protocol.AgentRef{}, err
		}
		sessionID = resolved
	}
	fresh := sessionID == ""
	if fresh {
		if err := sessions.ValidateCWD(cwd); err != nil {
			return protocol.AgentRef{}, err
		}
		minted, err := sessions.NewID(time.Now(), nil)
		if err != nil {
			return protocol.AgentRef{}, err
		}
		sessionID = minted
	} else if existing := r.agents[sessionID]; existing != nil {
		return r.acquireRef(existing), nil
	}
	var catalog *sessions.Catalog
	if !fresh {
		var catalogErr error
		if catalog, catalogErr = r.sessionCatalog(); catalogErr != nil {
			return protocol.AgentRef{}, catalogErr
		}
	}
	svc, err := r.startAgent(ID(parentSessionID), sessionID, cwd, !fresh, noSession, "", catalog)
	if err != nil {
		return protocol.AgentRef{}, err
	}
	r.agents[sessionID] = svc
	r.order = append(r.order, sessionID)
	svc.wireCompaction(r)
	r.publishLifecycle(sessionID, protocol.TopicSessionStart)
	return r.acquireRef(svc), nil
}

// Spawn starts a child agent under parentSessionID with a freshly minted
// session ID. An ephemeral child keeps its session in memory, so it never
// appears in the session list or survives a restart. The parent must be a
// live session in the registry.
func (r *Registry) Spawn(_ context.Context, parentSessionID string, ephemeral bool, system string) (protocol.AgentRef, error) {
	if parentSessionID == "" {
		return protocol.AgentRef{}, errors.New("agent: spawn needs a parent session ID")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	parent := r.agents[parentSessionID]
	if parent == nil {
		return protocol.AgentRef{}, errors.New("agent: unknown parent session " + parentSessionID)
	}
	sessionID, err := sessions.NewID(time.Now(), nil)
	if err != nil {
		return protocol.AgentRef{}, err
	}
	catalog, err := r.sessionCatalog()
	if err != nil {
		return protocol.AgentRef{}, err
	}
	svc, err := r.startAgent(ID(parentSessionID), sessionID, parent.cwd, false, ephemeral, system, catalog)
	if err != nil {
		return protocol.AgentRef{}, err
	}
	r.agents[sessionID] = svc
	r.order = append(r.order, sessionID)
	svc.wireCompaction(r)
	r.publishLifecycle(sessionID, protocol.TopicSessionStart)
	return r.acquireRef(svc), nil
}

// CloseAgent drops the agent of sessionID from the registry and closes its
// session store. A durable session file stays on disk and can be resumed
// later; an ephemeral session is released with its agent.
func (r *Registry) CloseAgent(_ context.Context, sessionID string) error {
	r.mu.Lock()
	svc := r.agents[sessionID]
	if svc != nil {
		delete(r.agents, sessionID)
		for i, id := range r.order {
			if id == sessionID {
				r.order = append(r.order[:i], r.order[i+1:]...)
				break
			}
		}
	}
	r.mu.Unlock()
	if svc == nil {
		return errors.New("agent: unknown session " + sessionID)
	}
	r.publishLifecycle(sessionID, protocol.TopicSessionEnd)
	svc.Close()
	return nil
}

// PublishMCPState sends the whole MCP server list to every live session. The
// list is daemon-wide, so each agent channel gets one copy. A failed publish
// to one session must not stop the rest.
func (r *Registry) PublishMCPState(servers []protocol.MCPServerSummary) {
	if r.hub == nil {
		return
	}
	r.mu.RLock()
	sessions := make([]string, 0, len(r.agents))
	for sessionID := range r.agents {
		sessions = append(sessions, sessionID)
	}
	r.mu.RUnlock()
	payload := protocol.TurnEvent{Topic: protocol.TopicMCPState, MCP: servers}
	for _, sessionID := range sessions {
		envelope := (&protocol.Envelope{
			Channel:   protocol.ChannelAgent,
			SessionID: sessionID,
			Topic:     protocol.TopicMCPState,
		}).Marshal(payload)
		r.hub.Publish(&envelope)
	}
}

// publishLifecycle announces a session coming up or going down on its agent
// channel.
func (r *Registry) publishLifecycle(sessionID string, topic protocol.Topic) {
	if r.hub == nil {
		return
	}
	envelope := (&protocol.Envelope{
		Channel:   protocol.ChannelAgent,
		SessionID: sessionID,
		Topic:     topic,
	}).Marshal(protocol.TurnEvent{Topic: topic})
	r.hub.Publish(&envelope)
}

// acquireRef builds the reference a client subscribes from: the session
// channel sequence now marks the point after the replayed transcript, so the
// hub's ring does not send already-replayed turns again. The session's saved
// selection rides along so a resumed screen shows the model and effort the
// session last used.
func (r *Registry) acquireRef(svc *agentService) protocol.AgentRef {
	selection := svc.sessions.Selection()
	ref := protocol.AgentRef{
		SessionID: svc.session,
		Model:     selection.Model,
		Effort:    selection.Effort,
	}
	if r.hub != nil {
		ref.Seq = r.hub.Seq(protocol.ChannelAgent)
	}
	return ref
}

// Transcript returns the stored rows of the session and the status of a turn
// still running.
func (r *Registry) Transcript(_ context.Context, sessionID string) (protocol.TranscriptView, error) {
	r.mu.RLock()
	svc := r.agents[sessionID]
	r.mu.RUnlock()
	if svc == nil {
		return protocol.TranscriptView{}, errors.New("agent: unknown session " + sessionID)
	}
	return svc.service.Transcript(), nil
}

// Skills returns the invocable skills from the session's current prompt
// snapshot, the same list the model sees.
func (r *Registry) Skills(ctx context.Context, sessionID string) ([]protocol.Skill, error) {
	r.mu.RLock()
	svc := r.agents[sessionID]
	r.mu.RUnlock()
	if svc == nil {
		return nil, errors.New("agent: unknown session " + sessionID)
	}
	// The snapshot builds off-loop, so a Skills call that races spawn waits
	// for it instead of reporting no skills.
	prompt := svc.awaitPrompt(ctx)
	if prompt == nil || len(prompt.Skills) == 0 {
		return nil, nil
	}
	out := make([]protocol.Skill, 0, len(prompt.Skills))
	for _, skill := range prompt.Skills {
		out = append(out, protocol.Skill{Name: skill.Name, Description: skill.Description})
	}
	return out, nil
}

// Mentions fuzzy-searches the files under the session's working directory for
// @mention completion.
func (r *Registry) Mentions(_ context.Context, sessionID, query string, limit int) ([]protocol.MentionFile, error) {
	r.mu.RLock()
	svc := r.agents[sessionID]
	r.mu.RUnlock()
	if svc == nil {
		return nil, errors.New("agent: unknown session " + sessionID)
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

// sessionCatalog returns the registry's shared session catalog, opening it on
// first use.
func (r *Registry) sessionCatalog() (*sessions.Catalog, error) {
	r.catalogOnce.Do(func() {
		root, err := sessions.DefaultRoot()
		if err != nil {
			r.catalogErr = err
			return
		}
		r.catalog, r.catalogErr = sessions.OpenCatalog(root)
	})
	return r.catalog, r.catalogErr
}

// Sessions lists every stored session for the resume picker, newest first,
// with Age rendered relative to now.
func (r *Registry) Sessions(_ context.Context, sessionID string) ([]protocol.SessionSummary, error) {
	r.mu.RLock()
	svc := r.agents[sessionID]
	r.mu.RUnlock()
	if svc == nil {
		return nil, errors.New("agent: unknown session " + sessionID)
	}
	catalog, err := r.sessionCatalog()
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

// MCP lists the daemon's configured MCP servers for the manager screen.
func (r *Registry) MCP(_ context.Context, sessionID string) ([]protocol.MCPServerSummary, error) {
	r.mu.RLock()
	svc := r.agents[sessionID]
	r.mu.RUnlock()
	if svc == nil {
		return nil, errors.New("agent: unknown session " + sessionID)
	}
	if r.mcp == nil {
		return nil, nil
	}
	return r.mcp.ServerSummaries(), nil
}

// MCPAction applies one operator action to an MCP server: reconnect it, turn it
// on or off, or change whether one of its tools is deferred.
func (r *Registry) MCPActionToken(_ context.Context, sessionID, server, action, tool, token string, enabled bool) error {
	return r.mcpAction(sessionID, server, action, tool, token, enabled)
}

func (r *Registry) MCPAction(_ context.Context, sessionID, server, action, tool string, enabled bool) error {
	return r.mcpAction(sessionID, server, action, tool, "", enabled)
}

func (r *Registry) mcpAction(sessionID, server, action, tool, token string, enabled bool) error {
	r.mu.RLock()
	svc := r.agents[sessionID]
	r.mu.RUnlock()
	if svc == nil {
		return errors.New("agent: unknown session " + sessionID)
	}
	if r.mcp == nil {
		return protocol.ErrorPayload{Code: protocol.CodeUnavailable, Message: "MCP is not configured"}
	}
	switch action {
	case protocol.MCPActionReconnect:
		r.mcp.Reconnect(server)
	case protocol.MCPActionSetEnabled:
		return r.mcp.SetEnabled(server, enabled)
	case protocol.MCPActionSetDeferred:
		return r.mcp.SetDeferred(server, tool, enabled)
	case protocol.MCPActionRemove:
		return r.mcp.Remove(server)
	case protocol.MCPActionSetToken:
		return r.mcp.SetToken(server, token)
	case protocol.MCPActionSignIn:
		return r.mcp.StartSignIn(server)
	default:
		return protocol.ErrorPayload{Code: protocol.CodeInvalidArgument, Message: "unknown MCP action " + action}
	}
	return nil
}

func (r *Registry) MCPAdd(_ context.Context, sessionID string, spec protocol.MCPAddSpec) error {
	r.mu.RLock()
	svc := r.agents[sessionID]
	r.mu.RUnlock()
	if svc == nil {
		return errors.New("agent: unknown session " + sessionID)
	}
	if r.mcp == nil {
		return protocol.ErrorPayload{Code: protocol.CodeUnavailable, Message: "MCP is not configured"}
	}
	return r.mcp.Add(spec)
}

// SetModel validates the session's model ref and effort level, saves the
// resolved pair on the session, publishes it on the session channel, and
// returns it.
func (r *Registry) SetModel(_ context.Context, sessionID, model, effort string) (protocol.ModelPayload, error) {
	r.mu.RLock()
	svc := r.agents[sessionID]
	r.mu.RUnlock()
	if svc == nil {
		return protocol.ModelPayload{}, errors.New("agent: unknown session " + sessionID)
	}
	snapshot, err := config.Load(svc.cwd)
	if err != nil {
		return protocol.ModelPayload{}, err
	}
	selection, err := config.ResolveModelPayload(snapshot, model, effort)
	if err != nil {
		return protocol.ModelPayload{}, err
	}
	if err := svc.sessions.SetSelection(selection.Model, selection.Effort); err != nil {
		return protocol.ModelPayload{}, err
	}
	if r.hub != nil {
		message := (&protocol.Envelope{
			Channel:   protocol.ChannelAgent,
			SessionID: svc.session,
			Topic:     protocol.TopicModelChanged,
		}).Marshal(selection)
		r.hub.Publish(&message)
	}
	return selection, nil
}

// Models lists the configured models for the session's working directory.
func (r *Registry) Models(_ context.Context, sessionID, model string) ([]protocol.ModelInfo, error) {
	r.mu.RLock()
	svc := r.agents[sessionID]
	r.mu.RUnlock()
	if svc == nil {
		return nil, errors.New("agent: unknown session " + sessionID)
	}
	snapshot, err := config.Load(svc.cwd)
	if err != nil {
		return nil, err
	}
	return config.ListModels(snapshot, model)
}

// Reload rebuilds every live session's prompt snapshot from disk, swaps the
// pointer so in-flight turns keep the old snapshot and the next turn uses the
// new one, and publishes the reload topic on each session channel. Every
// snapshot is built before any session is swapped, so a failure leaves every
// session on its old snapshot.
func (r *Registry) Reload(_ context.Context) (int, error) {
	r.mu.RLock()
	live := make([]*agentService, 0, len(r.order))
	for _, sessionID := range r.order {
		if svc := r.agents[sessionID]; svc != nil {
			live = append(live, svc)
		}
	}
	r.mu.RUnlock()

	home := system_prompt.UserHome()
	snapshots := make([]*system_prompt.Snapshot, len(live))
	for i, svc := range live {
		prompt, err := system_prompt.BuildSnapshot(home, svc.cwd)
		if err != nil {
			return 0, err
		}
		snapshots[i] = prompt
	}
	if r.mcp != nil {
		r.mcp.Reload()
	}
	for i, svc := range live {
		svc.prompts.Store(snapshots[i])
		svc.markReady()
		if r.hub != nil {
			envelope := protocol.Envelope{
				Channel:   protocol.ChannelAgent,
				SessionID: svc.session,
				Topic:     protocol.TopicReload,
			}
			r.hub.Publish(&envelope)
		}
	}
	return len(live), nil
}

// SubmitInput queues the prompt on the live agent of sessionID and returns
// the accepted sequence.
func (r *Registry) SubmitInput(_ context.Context, sessionID, text string) (uint64, error) {
	if text == "" {
		return 0, errors.New("agent: empty input")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	svc := r.agents[sessionID]
	if svc == nil {
		return 0, errors.New("agent: unknown session " + sessionID)
	}
	return svc.service.Submit(text)
}

// Cancel stops the running turn of sessionID.
func (r *Registry) Cancel(_ context.Context, sessionID string) error {
	r.mu.RLock()
	svc := r.agents[sessionID]
	r.mu.RUnlock()
	if svc == nil {
		return errors.New("agent: unknown session " + sessionID)
	}
	svc.service.Cancel()
	return nil
}

// DrainQueue removes the queued prompts behind the running turn and returns
// them joined.
func (r *Registry) DrainQueue(_ context.Context, sessionID string) (string, error) {
	r.mu.RLock()
	svc := r.agents[sessionID]
	r.mu.RUnlock()
	if svc == nil {
		return "", errors.New("agent: unknown session " + sessionID)
	}
	return svc.service.DrainPending(), nil
}

// Compact runs one manual compaction of the session's context.
func (r *Registry) Compact(ctx context.Context, sessionID, instructions string) (protocol.CompactionPayload, error) {
	r.mu.RLock()
	svc := r.agents[sessionID]
	r.mu.RUnlock()
	if svc == nil {
		return protocol.CompactionPayload{}, errors.New("agent: unknown session " + sessionID)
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
// idleGrace.
func (r *Registry) sweepIdleAgents() {
	defer close(r.sweepDone)
	ticker := time.NewTicker(r.sweep)
	defer ticker.Stop()
	idleSince := map[string]time.Time{}
	for {
		select {
		case <-r.done:
			return
		case now := <-ticker.C:
			r.closeIdleAgents(now, idleSince)
		}
	}
}

func (r *Registry) closeIdleAgents(now time.Time, idleSince map[string]time.Time) {
	r.mu.RLock()
	ids := append([]string(nil), r.order...)
	r.mu.RUnlock()

	subscribed := make(map[string]bool, len(ids))
	for _, sessionID := range ids {
		subscribed[sessionID] = r.subscribed(sessionID)
	}

	r.mu.Lock()
	kept := make([]string, 0, len(r.order))
	var closing []*agentService
	for _, sessionID := range r.order {
		svc := r.agents[sessionID]
		if svc == nil {
			delete(idleSince, sessionID)
			continue
		}
		if busy, seen := subscribed[sessionID]; !seen || busy {
			delete(idleSince, sessionID)
			kept = append(kept, sessionID)
			continue
		}
		since, seenIdle := idleSince[sessionID]
		if !seenIdle {
			idleSince[sessionID] = now
			registryLog.Infof("session=%s idle: no subscribed client", sessionID)
			kept = append(kept, sessionID)
			continue
		}
		if now.Sub(since) < r.idleGrace {
			kept = append(kept, sessionID)
			continue
		}
		registryLog.Infof("session=%s close idle: no client for %s", sessionID, now.Sub(since).Round(time.Millisecond))
		delete(r.agents, sessionID)
		delete(idleSince, sessionID)
		closing = append(closing, svc)
	}
	r.order = kept
	r.mu.Unlock()
	for _, svc := range closing {
		r.publishLifecycle(svc.session, protocol.TopicSessionEnd)
		svc.Close()
	}
}

func (r *Registry) subscribed(sessionID string) bool {
	if r.hub == nil {
		return false
	}
	return r.hub.Subscribers(protocol.ChannelAgent, sessionID) > 0
}

// Close stops the idle sweeper and every agent in the registry.
func (r *Registry) Close() {
	r.stopOnce.Do(func() { close(r.done) })
	r.mu.Lock()
	services := make([]*agentService, 0, len(r.agents))
	for _, svc := range r.agents {
		services = append(services, svc)
	}
	r.agents = map[string]*agentService{}
	r.order = nil
	r.mu.Unlock()
	registryLog.Infof("close registry agents=%d", len(services))
	for _, svc := range services {
		r.publishLifecycle(svc.session, protocol.TopicSessionEnd)
		svc.Close()
	}
	if r.catalog != nil {
		r.catalog.Close()
	}
	<-r.sweepDone
	if r.ownsMgr {
		_ = r.manager.Close(context.TODO())
	}
}

// startAgent starts the live agent for sessionID. cwd is the session's
// working directory. reopen opens the session store already on disk; a fresh
// session gets its store on the first turn, seeded with sessionID. The
// prompt snapshot builds on a goroutine; the first turn waits for it.
func (r *Registry) startAgent(parentID ID, sessionID, cwd string, reopen, noSession bool, systemOverride string, catalog *sessions.Catalog) (*agentService, error) {
	bctx, cancel := context.WithCancel(r.ctx)
	sessionsMgr := NewSessionManager(SessionConfig{
		CWD:             cwd,
		NoSession:       noSession,
		ID:              sessionID,
		ParentSessionID: string(parentID),
		Catalog:         catalog,
	})
	if reopen {
		if err := sessionsMgr.Resume(sessionID); err != nil {
			cancel()
			return nil, err
		}
		cwd = sessionsMgr.SessionCWD(cwd)
	}
	s := &agentService{session: sessionID, cwd: cwd, sessions: sessionsMgr, hub: r.hub, ready: make(chan struct{}), cancel: cancel, systemOverride: systemOverride, registry: r}
	go func() {
		prompt, err := system_prompt.BuildSnapshot(system_prompt.UserHome(), cwd)
		if err == nil {
			s.prompts.Store(prompt)
		}
		s.markReady()
	}()
	emitter := toolEmitter(r.hub, sessionID)
	setup := NewTurnSetup(TurnSetupDeps{
		CWD:            cwd,
		Sessions:       sessionsMgr,
		SystemOverride: systemOverride,
		Load:           config.Load,
		Select:         config.Select,
		NewStream: func(sel config.Selection) (StreamFunc, error) {
			clientConfig, err := sel.ClientConfigWith(r.auth)
			if err != nil {
				return nil, err
			}
			provider, err := providers.NewProvider(protocol.WireAPI(sel.Provider.WireAPI), clientConfig)
			if err != nil {
				return nil, err
			}
			return provider.Stream, nil
		},
		Borrow: func(ctx context.Context, out io.Writer) (ModelTool, func(), error) {
			prompt := r.withMCP(s.awaitPrompt(ctx))
			return r.borrow(ctx, cwd, prompt, out, emitter)
		},
		Prompt: func(sel *config.Selection, shell string, now time.Time) string {
			if prompt := r.withMCP(s.awaitPrompt(context.Background())); prompt != nil {
				return prompt.Build(sel, shell, now)
			}
			return ""
		},
	})
	s.service = NewService(bctx, ServiceOptions{
		ID:       ID(sessionID),
		ParentID: parentID,
		Sessions: sessionsMgr,
		Emit: func(ev protocol.TurnEvent) {
			ev.Session = sessionID
			if r.hub == nil {
				return
			}
			message := (&protocol.Envelope{
				Channel:   protocol.ChannelAgent,
				SessionID: sessionID,
				Topic:     ev.Topic,
			}).Marshal(ev)
			r.hub.Publish(&message)
		},
		Setup: setup,
	})
	return s, nil
}

func (r *Registry) borrow(ctx context.Context, cwd string, prompt *system_prompt.Snapshot, out io.Writer, emitter oxruntime.EventEmitter) (ModelTool, func(), error) {
	var functions []tools.Function
	if prompt != nil {
		functions = prompt.Functions
	} else {
		functions = oxruntime.DefaultFunctions(cwd, nil)
	}
	lease, release, err := r.manager.Borrow(ctx, func() *oxruntime.CodemodeTool {
		options := oxruntime.DefaultOptions()
		options.CWD = cwd
		options.Stdout = out
		options.Stderr = out
		options.Emitter = emitter
		return oxruntime.NewCodemodeTool(&options, out, functions...)
	})
	if err != nil {
		return nil, nil, err
	}
	return &leasedCodemode{lease: lease}, release, nil
}

// leasedCodemode adapts a runtime lease to an agent model tool.
type leasedCodemode struct {
	lease *oxruntime.Lease
}

func (c *leasedCodemode) Definition() protocol.ToolDefinition {
	var def protocol.ToolDefinition
	_ = c.lease.Eval(context.Background(), func(tool *oxruntime.CodemodeTool) error {
		def = tool.Definition()
		return nil
	})
	return def
}

func (c *leasedCodemode) Call(ctx context.Context, arguments json.RawMessage) (string, error) {
	var (
		result string
		err    error
	)
	waitErr := c.lease.Eval(ctx, func(tool *oxruntime.CodemodeTool) error {
		result, err = tool.Call(ctx, arguments)
		return nil
	})
	if waitErr != nil {
		return "", waitErr
	}
	return result, err
}

// wireCompaction attaches the compactor, the automatic compaction check the
// queue worker runs between turns, the worker-side compaction runner, and the
// running compaction snapshot. It runs once the registry holds the service,
// so hooks can reach the registry.
func (s *agentService) wireCompaction(r *Registry) {
	s.registry = r
	s.compactor = newCompactor(r, s)
	s.service.SetCompactDue(s.compactDue)
	s.service.SetCompactRunner(s.runCompaction)
	s.service.SetCompactionStatus(s.compactor.Status)
}

func newCompactor(r *Registry, svc *agentService) *Compactor {
	hooks := CompactionHooks{
		Active: func() *sessions.Store { return svc.sessions.Active() },
		Window: func() (int, int) {
			snapshot, err := config.Load(svc.cwd)
			if err != nil {
				return 0, 0
			}
			current := svc.sessions.Selection()
			sel, err := config.Select(snapshot, current.Model, current.Effort)
			if err != nil {
				return 0, 0
			}
			return sel.Model.MaxContext, sel.Model.MaxOutput
		},
		Summarizer: func(cfg CompactionConfig) (sessions.Summarizer, error) {
			return newSpawnSummarizer(r, svc.session, cfg)
		},
		Emit: func(name string, ev *CompactionEvent) {
			svc.emitCompaction(protocol.Topic(name), protocol.CompactionPayload{
				Cycle:        ev.Cycle,
				Reason:       ev.Reason,
				TokensBefore: ev.TokensBefore,
				TokensAfter:  ev.TokensAfter,
				Summary:      ev.Summary,
				DropRows:     ev.DropRows,
				Error:        ev.Error,
				Aborted:      ev.Aborted,
			})
		},
		Now: time.Now,
	}
	return NewCompactor(CompactionConfig{}, hooks)
}

func (s *agentService) reloadCompactionPolicy() {
	snapshot, err := config.Load(s.cwd)
	if err != nil {
		return
	}
	s.compactor.SetConfig(CompactionPolicy(snapshot, s.sessions.Selection()))
}

func (s *agentService) compactDue() bool {
	if s.systemOverride != "" {
		return false
	}
	s.reloadCompactionPolicy()
	return s.compactor.Due(s.sessions.Active())
}

func (s *agentService) emitCompaction(topic protocol.Topic, payload protocol.CompactionPayload) {
	if s.hub == nil {
		return
	}
	envelope := (&protocol.Envelope{
		Channel:   protocol.ChannelAgent,
		SessionID: s.session,
		Topic:     topic,
	}).Marshal(payload)
	s.hub.Publish(&envelope)
}

func (s *agentService) runCompaction(ctx context.Context, store *sessions.Store, reason, instructions string) (sessions.CompactionResult, error) {
	if store == nil {
		return sessions.CompactionResult{}, errCompactionUnavailable
	}
	s.reloadCompactionPolicy()
	return s.compactor.RunWith(ctx, reason, instructions)
}

func (s *agentService) Close() {
	s.closeOne.Do(func() {
		s.cancel()
		s.service.Close()
	})
}

// toolEmitter publishes the runtime's inner tool lifecycle events on the
// session's agent channel.
func toolEmitter(hub Hub, sessionID string) oxruntime.EventEmitter {
	if hub == nil {
		return nil
	}
	return emitterFunc(func(topic protocol.Topic, event any) {
		payload, ok := event.(protocol.ToolPayload)
		if !ok {
			return
		}
		message := (&protocol.Envelope{
			Channel:   protocol.ChannelAgent,
			SessionID: sessionID,
			Topic:     topic,
		}).Marshal(payload)
		hub.Publish(&message)
	})
}

type emitterFunc func(topic protocol.Topic, event any)

func (f emitterFunc) Emit(topic protocol.Topic, event any) { f(topic, event) }

// summaryRunner runs one summarization request through a provider stream.
type summaryRunner func(ctx context.Context, system, prompt string) (string, *protocol.Usage, error)

type runnerSummarizer struct {
	run summaryRunner
}

func newRunnerSummarizer(run summaryRunner) *runnerSummarizer {
	return &runnerSummarizer{run: run}
}

func (s *runnerSummarizer) Summarize(ctx context.Context, system, prompt string) (string, *protocol.Usage, error) {
	return s.run(ctx, system, prompt)
}

var _ sessions.Summarizer = (*runnerSummarizer)(nil)

const summaryTimeout = 5 * time.Minute

// spawnSummarizer runs each summarization as one ephemeral child agent
// spawned under the session being compacted.
type spawnSummarizer struct {
	registry *Registry
	parent   string
	model    string
	effort   string
}

func newSpawnSummarizer(r *Registry, parent string, cfg CompactionConfig) (*spawnSummarizer, error) {
	if r == nil || parent == "" {
		return nil, errors.New("agent: summarizer needs a registry and a parent session")
	}
	return &spawnSummarizer{registry: r, parent: parent, model: cfg.Model, effort: cfg.Effort}, nil
}

func (s *spawnSummarizer) Summarize(ctx context.Context, system, prompt string) (string, *protocol.Usage, error) {
	return s.registry.summarizeWith(ctx, s.parent, s.model, s.effort, system, prompt)
}

func (r *Registry) summarizeWith(ctx context.Context, parentID, model, effort, system, prompt string) (string, *protocol.Usage, error) {
	if r.summarizeFunc != nil {
		return r.summarizeFunc(ctx, parentID, system, prompt)
	}
	ref, err := r.Spawn(ctx, parentID, true, system)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = r.CloseAgent(ctx, ref.SessionID) }()
	if model != "" || effort != "" {
		if _, err := r.SetModel(ctx, ref.SessionID, model, effort); err != nil {
			return "", nil, err
		}
	}
	if r.hub == nil {
		return "", nil, errors.New("agent: summarizer needs a hub")
	}
	sub, cancel := r.hub.Subscribe(protocol.SubscribeRequest{
		Channel:   protocol.ChannelAgent,
		SessionID: ref.SessionID,
		FromSeq:   ref.Seq,
	})
	defer cancel()
	if _, err := r.SubmitInput(ctx, ref.SessionID, prompt); err != nil {
		return "", nil, err
	}
	var text strings.Builder
	var usage *protocol.Usage
	timeout := time.NewTimer(summaryTimeout)
	defer timeout.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", nil, ctx.Err()
		case <-timeout.C:
			return "", nil, errors.New("agent: summarizer timed out")
		case env, ok := <-sub:
			if !ok {
				return "", nil, errors.New("agent: summarizer stream closed")
			}
			var ev protocol.TurnEvent
			if err := env.Decode(&ev); err != nil {
				continue
			}
			switch ev.Topic {
			case protocol.TopicTextDelta:
				text.WriteString(ev.Text)
			case protocol.TopicUsage:
				if ev.UsageState != nil {
					turn := ev.UsageState.Turn
					usage = &turn
				}
			case protocol.TopicTurnEnd:
				if ev.Error != "" {
					return "", nil, errors.New(ev.Error)
				}
				return text.String(), usage, nil
			case protocol.TopicTurnCanceled:
				return "", nil, context.Canceled
			}
		}
	}
}

// withMCP merges the daemon's shared MCP tools into a snapshot for one turn.
// The stored snapshot stays builtin-only and nothing subscribes to the MCP
// source, so a tool that lands while a session idles shows up on that
// session's next turn.
func (r *Registry) withMCP(snap *system_prompt.Snapshot) *system_prompt.Snapshot {
	if snap == nil || r.mcp == nil {
		return snap
	}
	fns := r.mcp.Functions()
	if len(fns) == 0 {
		return snap
	}
	next := snap.WithFunctions(fns)
	next.SharedNote = "shared"
	return next
}
