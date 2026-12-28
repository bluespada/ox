package agent

import "github.com/bluespada/ox/internal/core/state"

// DefaultCapacity bounds the controller's message ring and read ring. A size
// of 1024 keeps a burst of submits and reads in flight without a retry.
const DefaultCapacity = 1024

// NewActor builds the actor that owns one agent's State. apply is the state
// machine: every message passes through it on the owner goroutine.
func NewActor(initial *State, capacity int, apply func(*State, Message)) (*state.Actor[State, Message], error) {
	if initial.Queue == nil {
		initial.Queue = NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 0, 0, 0)
	}
	initial.Status = StatusIdle
	return state.New(*initial, capacity, apply)
}

// read runs fn against the live state through the actor.
func read(a *state.Actor[State, Message], fn func(*State)) error {
	return a.Read(state.NewReadReq(fn))
}
