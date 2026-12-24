package app

import (
	"context"
	"sync"

	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/schema/events/payload"
)

// State is the process-wide state: the agent registry, the bus, and the
// listeners. Runtime state lives in each agent's actor, never here.
type State struct {
	mu        sync.RWMutex
	agents    map[string]*Agent
	order     []string
	bus       *bus.Bus
	listeners []Listener
}

// Agent is one addressable agent: its ID, controller, session manager, and
// compaction guard. Construction belongs to the wiring, not the registry.
type Agent struct {
	ID         agent.ID
	Controller *agent.Controller
	Sessions   *agent.SessionManager
	Compactor  *agent.Compactor
}

// Listener receives one named event for one agent.
type Listener interface {
	Deliver(agentID, name string, ev any)
}

// NewState builds an empty registry over b.
func NewState(b *bus.Bus) *State {
	return &State{agents: map[string]*Agent{}, bus: b}
}

// AddAgent registers a, replacing any agent with the same ID.
func (s *State) AddAgent(a *Agent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := a.ID.String()
	if _, exists := s.agents[id]; !exists {
		s.order = append(s.order, id)
	}
	s.agents[id] = a
}

// RemoveAgent unregisters the agent with id and reports whether it existed.
func (s *State) RemoveAgent(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.agents[id]; !ok {
		return false
	}
	delete(s.agents, id)
	for i, existing := range s.order {
		if existing == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	return true
}

// Agent returns the agent with id, or nil.
func (s *State) Agent(id string) *Agent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.agents[id]
}

// List returns the agents in registration order.
func (s *State) List() []*Agent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Agent, 0, len(s.order))
	for _, id := range s.order {
		if a, ok := s.agents[id]; ok {
			out = append(out, a)
		}
	}
	return out
}

// Shutdown closes the bus after the registry stops routing.
func (s *State) Shutdown(ctx context.Context) error {
	if s.bus == nil {
		return nil
	}
	return s.bus.Shutdown(ctx)
}

// Bus returns the app bus.
func (s *State) Bus() *bus.Bus { return s.bus }

// AddListener registers l for every agent's events.
func (s *State) AddListener(l Listener) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listeners = append(s.listeners, l)
}

// emit publishes a named event for the app's agent through the registry's
// listeners. A test App built without a bus and registry drops it; an agent
// not yet in the registry is registered first so its events still route.
func (a *App) emit(name string, ev any) {
	if a.state == nil {
		if a.bus != nil {
			emitAny(a.bus, name, ev)
		}
		return
	}
	_ = a.agentHandle()
	a.state.deliver(a.agentID.String(), name, ev)
}

// emitAny preserves the payload's concrete type so the bus handler registered
// for that payload type receives it; a plain Emit on an any erases the type.
func emitAny(b *bus.Bus, name string, ev any) {
	switch typed := ev.(type) {
	case payload.TurnEvent:
		_ = b.Emit(name, typed)
	case payload.CompactionPayload:
		_ = b.Emit(name, typed)
	case payload.QueuePayload:
		_ = b.Emit(name, typed)
	}
}

// deliver fans an event out to every listener, skipping agents that were
// removed after the event was created.
func (s *State) deliver(agentID, name string, ev any) {
	s.mu.RLock()
	if _, ok := s.agents[agentID]; !ok {
		s.mu.RUnlock()
		return
	}
	listeners := append([]Listener(nil), s.listeners...)
	s.mu.RUnlock()
	for _, l := range listeners {
		l.Deliver(agentID, name, ev)
	}
}
