package app

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/providers"
	"github.com/bluespada/ox/internal/transport"
	"github.com/bluespada/ox/internal/util/resolve"
)

// agentService wires one agent.Service to the transport: turn events go out
// on the agent channel, and the unary Actions RPC submits prompts.
type agentService struct {
	id       agent.ID
	hub      *transport.Hub
	service  *agent.Service
	prompts  atomic.Pointer[promptSnapshot]
	cancel   context.CancelFunc
	closeOne sync.Once
}

func startAgentService(ctx context.Context, hub *transport.Hub, rt *runtimeService, opts Options) (*agentService, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	id, err := agent.NewID(time.Now(), nil)
	if err != nil {
		return nil, err
	}
	bctx, cancel := context.WithCancel(ctx)
	s := &agentService{id: id, hub: hub, cancel: cancel}
	home := ""
	if resolver, err := resolve.Default(); err == nil {
		home = resolver.HomeDir()
	}
	prompt, err := buildPromptSnapshot(home, rt.cwd)
	if err != nil {
		cancel()
		return nil, err
	}
	s.prompts.Store(prompt)
	s.service = agent.NewService(bctx, agent.ServiceOptions{
		ID: id,
		Emit: func(ev protocol.TurnEvent) {
			ev.Agent = id.String()
			hub.Publish(protocol.Envelope{
				Channel: protocol.ChannelAgent,
				AgentID: id.String(),
				Topic:   ev.Topic,
			}.Marshal(ev))
		},
		Setup: turnSetup(rt, opts, &s.prompts),
	})
	return s, nil
}

// SubmitInput implements transport.Actions: it queues the prompt on the
// agent and returns the accepted sequence. agentID is optional; when set it
// must name this agent.
func (s *agentService) SubmitInput(_ context.Context, agentID, _, text string) (uint64, error) {
	if text == "" {
		return 0, errors.New("app: empty input")
	}
	if agentID != "" && agentID != s.id.String() {
		return 0, errors.New("app: unknown agent " + agentID)
	}
	return s.service.Submit(text)
}

func turnSetup(rt *runtimeService, opts Options, prompts *atomic.Pointer[promptSnapshot]) func() (agent.TurnSetup, error) {
	return func() (agent.TurnSetup, error) {
		snapshot, err := config.Load(rt.cwd)
		if err != nil {
			return agent.TurnSetup{}, err
		}
		sel, err := config.Select(snapshot, opts.Model, opts.Effort)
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
			system = prompt.build(sel, snapshot.Settings.Shell(), time.Now())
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
