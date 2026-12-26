package runtime

import (
	"context"

	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/protocol"
)

// busEmitter adapts a bus to the runtime's EventEmitter seam: the same
// wiring app does in production.
type busEmitter struct{ bus *bus.Bus }

func (e busEmitter) Emit(topic protocol.Topic, event any) {
	switch typed := event.(type) {
	case protocol.ToolPayload:
		_ = e.bus.Emit(string(topic), typed)
	}
}

// busCancelSignals adapts a bus to the runtime's CancelSignals seam.
func busCancelSignals(b *bus.Bus) func(onCancel func(name string)) (func(), error) {
	return func(onCancel func(name string)) (func(), error) {
		return b.Subscribe(string(protocol.TopicToolCancel), func(_ context.Context, signal protocol.ToolCancelPayload) {
			onCancel(signal.Name)
		})
	}
}

func wireBus(options *Options, b *bus.Bus) {
	options.Emitter = busEmitter{bus: b}
	options.CancelSignals = busCancelSignals(b)
}
