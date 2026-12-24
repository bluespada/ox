// Package providers maps a transport wire API to the client that speaks it.
// The registry is copy-on-write: Resolve loads one atomic pointer and reads
// the map it publishes, so lookups take no lock.
package providers

import (
	"context"
	"fmt"
	"sync/atomic"

	anthropiccompat "github.com/bluespada/ox/internal/providers/anthropic-compat"
	openaicompat "github.com/bluespada/ox/internal/providers/openai-compat"
	"github.com/bluespada/ox/internal/schema/transport"
)

// StreamFunc opens a provider stream for one request.
type StreamFunc = func(ctx context.Context, req *transport.Request) (transport.Stream, error)

// Factory builds a stream function from one provider's client config, so a
// registry entry names a client without importing it.
type Factory func(cfg transport.ClientConfig) StreamFunc

type table map[transport.WireAPI]Factory

// Registry resolves a wire API to its stream function. Register publishes a
// new table with one atomic CAS; Resolve only loads the published table.
type Registry struct {
	table atomic.Pointer[table]
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	r := &Registry{}
	empty := table{}
	r.table.Store(&empty)
	return r
}

var defaultRegistry = newDefaultRegistry()

// Default returns the process-wide registry seeded with the bundled compat
// clients.
func Default() *Registry { return defaultRegistry }

func newDefaultRegistry() *Registry {
	r := NewRegistry()
	mustRegister(r, transport.OpenAIResponses, func(cfg transport.ClientConfig) StreamFunc {
		return openaicompat.New(cfg).StreamResponses
	})
	mustRegister(r, transport.OpenAICompletions, func(cfg transport.ClientConfig) StreamFunc {
		return openaicompat.New(cfg).StreamCompletions
	})
	mustRegister(r, transport.AnthropicMessages, func(cfg transport.ClientConfig) StreamFunc {
		return anthropiccompat.New(cfg).StreamMessages
	})
	return r
}

func mustRegister(r *Registry, wireAPI transport.WireAPI, factory Factory) {
	if err := r.Register(wireAPI, factory); err != nil {
		panic(err)
	}
}

func (r *Registry) load() table {
	if r == nil {
		return nil
	}
	ptr := r.table.Load()
	if ptr == nil {
		return nil
	}
	return *ptr
}

// Register adds or replaces the client for wireAPI. It is safe for concurrent
// use and publishes through one atomic CAS, retrying if another caller won.
func (r *Registry) Register(wireAPI transport.WireAPI, factory Factory) error {
	if r == nil {
		return ErrNilRegistry
	}
	if wireAPI == "" {
		return ErrInvalidWireAPI
	}
	if factory == nil {
		return ErrNilFactory
	}
	for {
		current := r.load()
		next := make(table, len(current)+1)
		for k, v := range current {
			next[k] = v
		}
		next[wireAPI] = factory
		old := r.table.Load()
		if r.table.CompareAndSwap(old, &next) {
			return nil
		}
	}
}

// Resolve returns the stream function registered for wireAPI, built from cfg.
// It returns ErrUnknownWireAPI when no client is registered for the wire API.
func (r *Registry) Resolve(wireAPI transport.WireAPI, cfg transport.ClientConfig) (StreamFunc, error) {
	factory := r.load()[wireAPI]
	if factory == nil {
		return nil, fmt.Errorf("%w: %q", ErrUnknownWireAPI, wireAPI)
	}
	return factory(cfg), nil
}
