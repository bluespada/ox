package app

import (
	"context"
	"testing"

	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/bus"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/tui/state"
)

func TestShouldEmitQueueEventsOnBusWhenQueuedAndDelivered(t *testing.T) {
	eventBus, err := bus.New(bus.Options{})
	if err != nil {
		t.Fatalf("bus.New error: %v", err)
	}
	t.Cleanup(func() { _ = eventBus.Shutdown(context.Background()) })
	submits := make(chan payload.QueuePayload, 4)
	enqueued := make(chan payload.QueuePayload, 4)
	delivered := make(chan payload.QueuePayload, 4)
	if err := eventBus.On(events.EventInputSubmit, func(_ context.Context, ev payload.QueuePayload) { submits <- ev }); err != nil {
		t.Fatalf("bus.On error: %v", err)
	}
	if err := eventBus.On(events.EventQueueEnqueued, func(_ context.Context, ev payload.QueuePayload) { enqueued <- ev }); err != nil {
		t.Fatalf("bus.On error: %v", err)
	}
	if err := eventBus.On(events.EventQueueDelivered, func(_ context.Context, ev payload.QueuePayload) { delivered <- ev }); err != nil {
		t.Fatalf("bus.On error: %v", err)
	}

	store := state.New(state.State{})
	c := newTurnController(context.Background(), &App{bus: eventBus}, store)
	release := make(chan struct{})
	c.setTurn(func(_ context.Context, _ string, hooks agent.Hooks) error {
		<-release
		hooks.OnDelivered(payload.ModeSteer, "second")
		return nil
	})
	c.submit("first")
	if got := <-submits; got.Text != "first" || got.Mode != payload.ModeSteer {
		t.Fatalf("input_submit = %+v, want first/steer", got)
	}
	c.submit("second")
	if got := <-enqueued; got.Text != "second" || got.Mode != payload.ModeSteer {
		t.Fatalf("queue_enqueued = %+v, want second/steer", got)
	}
	if got := <-submits; got.Text != "second" || got.Mode != payload.ModeSteer {
		t.Fatalf("input_submit = %+v, want second/steer", got)
	}
	close(release)
	if got := <-delivered; got.Text != "second" || got.Mode != payload.ModeSteer {
		t.Fatalf("queue_delivered = %+v, want second/steer", got)
	}
	waitIdle(t, c)
}
