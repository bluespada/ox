package app

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/core/skills"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/providers"
	"github.com/bluespada/ox/internal/runtime"
	"github.com/bluespada/ox/internal/transport"
)

// agentService is the live agent of one session: its ID is the session ID, so
// the pool, the event channel, and the unary actions all address it by that
// one value. The session store is created on the first turn or first
// selection, seeded with the same ID, so merely attaching leaves nothing on
// disk. The session's model and effort live in the session manager, not here.
type agentService struct {
	session  string
	cwd      string
	sessions *agent.SessionManager
	hub      *transport.Hub
	service  *agent.Service
	prompts  atomic.Pointer[promptSnapshot]
	cancel   context.CancelFunc
	closeOne sync.Once
	// systemOverride replaces the prompt snapshot system text when set, for
	// a spawned helper such as the compaction summarizer.
	systemOverride string
	pool           *agentPool
	compactor      *agent.Compactor
}

// startAgentService starts the live agent for sessionID. cwd is the session's
// working directory: the client's cwd for a fresh session, the stored
// session's cwd when reopening one. reopen opens the session store already on
// disk; a fresh session gets its store on the first turn, seeded with
// sessionID.
func startAgentService(ctx context.Context, hub *transport.Hub, rt *runtimeService, parentID agent.ID, sessionID, cwd string, reopen, noSession bool, systemOverride string, catalog *sessions.Catalog) (*agentService, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	bctx, cancel := context.WithCancel(ctx)
	sessionsMgr := agent.NewSessionManager(agent.SessionConfig{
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
	s := &agentService{session: sessionID, cwd: cwd, sessions: sessionsMgr, hub: hub, cancel: cancel, systemOverride: systemOverride}
	prompt, err := buildPromptSnapshot(userHome(), cwd)
	if err != nil {
		cancel()
		return nil, err
	}
	s.prompts.Store(prompt)
	s.service = agent.NewService(bctx, agent.ServiceOptions{
		ID:       agent.ID(sessionID),
		ParentID: parentID,
		Sessions: sessionsMgr,
		Emit: func(ev protocol.TurnEvent) {
			ev.Session = sessionID
			message := (&protocol.Envelope{
				Channel:   protocol.ChannelAgent,
				SessionID: sessionID,
				Topic:     ev.Topic,
			}).Marshal(ev)
			hub.Publish(&message)
		},
		Setup: turnSetup(rt, cwd, sessionsMgr, &s.prompts, systemOverride, toolEmitter(hub, sessionID)),
	})
	return s, nil
}

// wireCompaction attaches the compactor, the automatic compaction check the
// queue worker runs between turns, the worker-side compaction runner, and the
// running compaction snapshot. It runs once the pool holds the service, so
// hooks can reach the pool.
func (s *agentService) wireCompaction(pool *agentPool) {
	s.pool = pool
	s.compactor = newCompactor(pool, s)
	s.service.SetCompactDue(s.compactDue)
	s.service.SetCompactRunner(s.runCompaction)
	s.service.SetCompactionStatus(s.compactor.Status)
}

// turnSetup resolves each turn's model, effort, system prompt, provider, and
// cost. The session's saved selection wins when set; otherwise config defaults
// apply. Config is reloaded every turn, so edits land on the next turn.
func turnSetup(rt *runtimeService, cwd string, sessions *agent.SessionManager, prompts *atomic.Pointer[promptSnapshot], systemOverride string, emitter runtime.EventEmitter) func() (agent.TurnSetup, error) {
	return func() (agent.TurnSetup, error) {
		snapshot, err := config.Load(cwd)
		if err != nil {
			return agent.TurnSetup{}, err
		}
		current := sessions.Selection()
		sel, err := config.Select(snapshot, current.Model, current.Effort)
		if err != nil {
			return agent.TurnSetup{}, err
		}
		clientConfig, err := sel.ClientConfig()
		if err != nil {
			return agent.TurnSetup{}, err
		}
		provider, err := providers.NewProvider(protocol.WireAPI(sel.Provider.WireAPI), clientConfig)
		if err != nil {
			return agent.TurnSetup{}, err
		}
		// A system override marks a helper agent such as the compaction
		// summarizer, which runs without tools.
		var borrow func(ctx context.Context, out io.Writer) (agent.ModelTool, func(), error)
		if systemOverride == "" {
			borrow = func(ctx context.Context, out io.Writer) (agent.ModelTool, func(), error) {
				var registry *skills.Registry
				if prompt := prompts.Load(); prompt != nil {
					registry = prompt.registry
				}
				return rt.borrow(cwd, registry, ctx, out, emitter)
			}
		}
		system := systemOverride
		if system == "" {
			if prompt := prompts.Load(); prompt != nil {
				system = prompt.build(&sel, snapshot.Settings.Shell(), time.Now())
			}
		}
		reasoning := sel.Model.Reasoning != nil && *sel.Model.Reasoning
		return agent.TurnSetup{
			Model: protocol.Model{
				ID:        sel.ModelID,
				Reasoning: reasoning,
				MaxOutput: sel.Model.MaxOutput,
			},
			System:        system,
			Effort:        sel.Effort,
			ContextWindow: sel.Model.MaxContext,
			Stream:        provider.Stream,
			Cost: func(usage *protocol.Usage) *protocol.Cost {
				return config.CalculateCost(sel.Model.Cost, usage)
			},
			Borrow: borrow,
		}, nil
	}
}

// toolEmitter publishes the runtime's inner tool lifecycle events on the
// session's agent channel, so a client sees each function a codemode script
// runs start and finish.
func toolEmitter(hub *transport.Hub, sessionID string) runtime.EventEmitter {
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

// emitterFunc adapts a function to the runtime's EventEmitter seam.
type emitterFunc func(topic protocol.Topic, event any)

func (f emitterFunc) Emit(topic protocol.Topic, event any) { f(topic, event) }

func (s *agentService) Close() {
	s.closeOne.Do(func() {
		s.cancel()
		s.service.Close()
	})
}
