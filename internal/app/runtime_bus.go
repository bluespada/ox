package app

import (
	"context"

	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
)

// busEmitter adapts the app bus to the runtime's event seam, so the runtime
// package never imports core/bus.
type busEmitter struct{ bus *bus.Bus }

// Emit publishes a runtime event on the bus when its payload type is one the
// bus carries.
func (e busEmitter) Emit(name string, event any) {
	if e.bus == nil {
		return
	}
	if tool, ok := event.(payload.ToolCallPayload); ok {
		_ = e.bus.Emit(name, tool)
	}
}

// busCancelSignals adapts the app bus cancel topic to the runtime's
// cancellation seam.
func busCancelSignals(b *bus.Bus) func(onCancel func(name string)) (func(), error) {
	return func(onCancel func(name string)) (func(), error) {
		return b.Subscribe(events.EventToolCancel, func(_ context.Context, signal payload.ToolCancelPayload) {
			onCancel(signal.Name)
		})
	}
}
