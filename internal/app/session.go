package app

import (
	"context"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tui/state"
)

// turnController connects the screen's store to the agent controller: it
// implements commands.Host and mirrors controller changes into the TUI store.
// The turn state machine itself lives in core/agent.Controller.
type turnController struct {
	app     *App
	store   *state.Store
	control *agent.Controller
	ctx     context.Context
}

func newTurnController(ctx context.Context, app *App, store *state.Store) *turnController {
	steeringMode, followUpMode, maxItems, maxItemBytes, maxBytes := config.DefaultQueueSettings()
	if snapshot := app.currentSnapshot(); snapshot != nil && snapshot.Settings != nil && snapshot.Settings.Queue != nil {
		q := snapshot.Settings.Queue
		if q.SteeringMode != "" {
			steeringMode = q.SteeringMode
		}
		if q.FollowUpMode != "" {
			followUpMode = q.FollowUpMode
		}
		if q.MaxItems > 0 {
			maxItems = q.MaxItems
		}
		if q.MaxItemBytes > 0 {
			maxItemBytes = q.MaxItemBytes
		}
		if q.MaxBytes > 0 {
			maxBytes = q.MaxBytes
		}
	}
	queue := agent.NewOrderedQueue(agent.QueueMode(steeringMode), agent.QueueMode(followUpMode), maxItems, maxItemBytes, maxBytes)
	adapter := &turnController{app: app, store: store, ctx: ctx}
	adapter.control = agent.NewController(agent.ControllerOptions{
		Context: ctx,
		Queue:   queue,
		Turn: func(ctx context.Context, prompt string, hooks agent.Hooks) error {
			_, err := adapter.app.runTurnHooks(ctx, prompt, hooks)
			return err
		},
		Emit:    adapter.emit,
		Observe: adapter,
		Gate:    func() bool { return app.compactor == nil || !app.compactor.Running() },
	})
	return adapter
}

// Busy implements commands.Host.
func (c *turnController) Busy() bool { return c.control.Busy() }

// setTurn replaces the turn function the controller spawns, for tests that
// drive the state machine with a fake turn instead of a provider.
func (c *turnController) setTurn(turn func(context.Context, string, agent.Hooks) error) {
	queue := c.control.Queue()
	old := c.control
	defer old.Close()
	c.control = agent.NewController(agent.ControllerOptions{
		Context: c.ctx,
		Queue:   queue,
		Turn:    turn,
		Emit:    c.emit,
		Observe: c,
		Gate:    func() bool { return c.app.compactor == nil || !c.app.compactor.Running() },
	})
}

func (c *turnController) submit(prompt string) {
	if c.dispatch(prompt) {
		return
	}
	c.control.Submit(prompt)
}

func (c *turnController) flush() (string, bool) { return c.control.Flush() }

func (c *turnController) cancel() { c.control.Cancel() }

// ResetDraft implements commands.Host.
func (c *turnController) ResetDraft() {
	state.SetDraft(c.store, "")
	state.SetCursor(c.store, ranch.InputCursor{})
}

// Submitted records a submitted prompt in the screen's transcript.
func (c *turnController) Submitted(prompt string) { state.Submit(c.store, prompt) }

// Enqueued adds a queued message to the visible queue.
func (c *turnController) Enqueued(text, mode string) { state.Enqueue(c.store, text, mode) }

// Delivered records a queued message entering the transcript.
func (c *turnController) Delivered(text string) { state.DeliverQueued(c.store, text) }

// Noted appends a system note.
func (c *turnController) Noted(text string) { state.Note(c.store, text) }

// QueueCleared empties the visible queue.
func (c *turnController) QueueCleared() { state.ClearQueue(c.store) }

// DraftAppend returns leftovers to the composer draft.
func (c *turnController) DraftAppend(text string) {
	c.store.Update(func(st *state.State) {
		if st.Draft == "" {
			st.Draft = text
			return
		}
		st.Draft += "\n" + text
	})
}

// Usage folds a response's usage into the status figures.
func (c *turnController) Usage(usage *transport.Usage, contextWindow int) {
	state.UpdateUsage(c.store, usage, contextWindow)
}

func (c *turnController) emit(name string, event any) {
	if c.app.bus == nil {
		return
	}
	switch typed := event.(type) {
	case agent.QueueEvent:
		ev := payload.QueuePayload{Text: typed.Text, Mode: typed.Mode, Reason: typed.Reason}
		ev.Agent = c.app.agentID.String()
		_ = c.app.bus.Emit(name, ev)
	default:
		_ = c.app.bus.Emit(name, event)
	}
}
