package app

import (
	"sync"

	"github.com/bluespada/ox/internal/core/agent"
)

// State is the process-lifetime global state shared across the app, like a
// game-server engine holding its rooms. The read-write mutex guards the agent
// map, keyed by session ID, so one writer at a time can change it while
// readers list it.
type State struct {
	mu     sync.RWMutex
	Agents map[agent.ID]*agent.Agent
}

// NewState returns an empty state.
func NewState() *State {
	return &State{Agents: map[agent.ID]*agent.Agent{}}
}

// Add registers an agent, replacing any agent with the same ID.
func (s *State) Add(a *agent.Agent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Agents[a.ID()] = a
}

// Agent returns the agent with id, or nil.
func (s *State) Agent(id agent.ID) *agent.Agent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Agents[id]
}

// Remove unregisters the agent with id.
func (s *State) Remove(id agent.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.Agents, id)
}

// List returns every registered agent.
func (s *State) List() []*agent.Agent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*agent.Agent, 0, len(s.Agents))
	for _, a := range s.Agents {
		out = append(out, a)
	}
	return out
}
