package app

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/providers"
	"github.com/bluespada/ox/internal/transport"
)

// agentService is the live agent of one session: its ID is the session ID, so
// the pool, the event channel, and the unary actions all address it by that
// one value. The session store itself is created on the first turn, seeded
// with the same ID, so merely attaching leaves nothing on disk.
type agentService struct {
	session   string
	sessions  *agent.SessionManager
	hub       *transport.Hub
	service   *agent.Service
	prompts   atomic.Pointer[promptSnapshot]
	selection atomic.Pointer[protocol.ModelPayload]
	cancel    context.CancelFunc
	closeOne  sync.Once
}

// startAgentService starts the live agent for sessionID. reopen opens the
// session store already on disk; a fresh session gets its store on the first
// turn, seeded with sessionID.
func startAgentService(ctx context.Context, hub *transport.Hub, rt *runtimeService, parentID agent.ID, sessionID string, reopen, noSession bool) (*agentService, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	bctx, cancel := context.WithCancel(ctx)
	sessionsMgr := agent.NewSessionManager(agent.SessionConfig{CWD: rt.cwd, NoSession: noSession, ID: sessionID})
	if reopen {
		if err := sessionsMgr.Resume(sessionID); err != nil {
			cancel()
			return nil, err
		}
	}
	s := &agentService{session: sessionID, sessions: sessionsMgr, hub: hub, cancel: cancel}
	prompt, err := buildPromptSnapshot(userHome(), rt.cwd)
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
		Setup: turnSetup(rt, &s.selection, &s.prompts),
	})
	return s, nil
}

// turnSetup resolves each turn's model, effort, system prompt, provider, and
// cost. The session's stored selection wins when set; otherwise config
// defaults apply. Config is reloaded every turn, so edits land on the next
// turn.
func turnSetup(rt *runtimeService, selection *atomic.Pointer[protocol.ModelPayload], prompts *atomic.Pointer[promptSnapshot]) func() (agent.TurnSetup, error) {
	return func() (agent.TurnSetup, error) {
		snapshot, err := config.Load(rt.cwd)
		if err != nil {
			return agent.TurnSetup{}, err
		}
		model, effort := "", ""
		if current := selection.Load(); current != nil {
			model, effort = current.Model, current.Effort
		}
		sel, err := config.Select(snapshot, model, effort)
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
		system := ""
		if prompt := prompts.Load(); prompt != nil {
			system = prompt.build(&sel, snapshot.Settings.Shell(), time.Now())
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
			Borrow: rt.borrow,
		}, nil
	}
}

func (s *agentService) Close() {
	s.closeOne.Do(func() {
		s.cancel()
		s.service.Close()
	})
}
