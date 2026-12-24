package app

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tui/state"
)

// queuedItem is one message in the screen controller's queues, kept in global
// enqueue order so flush and delivery match the order the user sent them.
type queuedItem struct {
	mode string
	text string
}

// turnController owns the screen's active turn and the steering and
// follow-up queues. It lives for the whole screen, unlike the per-turn Agent
// it hands to runTurnWith, so a queued message outlives one turn.
type turnController struct {
	app      *App
	ctx      context.Context
	store    *state.Store
	steering *agent.Queue
	followUp *agent.Queue
	seq      *turnSeq
	run      func(context.Context, string, turnOutput, turnHooks) error

	mu      sync.Mutex
	busy    bool
	current *agent.Agent
	order   []queuedItem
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
	return &turnController{
		app:      app,
		ctx:      ctx,
		store:    store,
		steering: agent.NewQueue(agent.QueueMode(steeringMode), maxItems, maxItemBytes, maxBytes),
		followUp: agent.NewQueue(agent.QueueMode(followUpMode), maxItems, maxItemBytes, maxBytes),
		seq:      &turnSeq{},
		run:      app.runTurnWith,
	}
}

// submit starts a turn when idle, or queues the message as steering or
// follow-up when a turn runs.
func (c *turnController) submit(prompt string) {
	if c.dispatch(prompt) {
		return
	}
	c.emitQueue(events.EventInputSubmit, payload.QueuePayload{Text: prompt, Mode: payload.ModeSteer})
	if c.begin(prompt) {
		return
	}
	c.enqueue(prompt, payload.ModeSteer)
}

// begin starts a turn for prompt when the controller is idle.
func (c *turnController) begin(prompt string) bool {
	c.mu.Lock()
	if c.busy || c.app.compacting.Load() {
		c.mu.Unlock()
		return false
	}
	c.busy = true
	c.mu.Unlock()
	state.Submit(c.store, prompt)
	c.startTurn(prompt)
	return true
}

func (c *turnController) enqueue(prompt, mode string) {
	queue := c.steering
	if mode == payload.ModeFollowUp {
		queue = c.followUp
	}
	if err := queue.Enqueue(prompt); err != nil {
		reason := queueRejection(err)
		state.Note(c.store, reason)
		c.emitQueue(events.EventQueueDropped, payload.QueuePayload{Text: prompt, Mode: mode, Reason: reason})
		return
	}
	c.mu.Lock()
	c.order = append(c.order, queuedItem{mode: mode, text: prompt})
	current := c.current
	c.mu.Unlock()
	state.Enqueue(c.store, prompt, mode)
	c.emitQueue(events.EventQueueEnqueued, payload.QueuePayload{Text: prompt, Mode: mode})
	_ = current
}

// flush restores every queued message, oldest first, to the composer draft.
func (c *turnController) flush() (string, bool) {
	c.mu.Lock()
	items := c.order
	c.order = nil
	c.mu.Unlock()
	if len(items) == 0 {
		return "", false
	}
	c.steering.Clear()
	c.followUp.Clear()
	texts := make([]string, 0, len(items))
	for _, item := range items {
		texts = append(texts, item.text)
	}
	c.store.Update(func(st *state.State) { st.Queue = nil })
	c.emitQueue(events.EventQueueCleared, payload.QueuePayload{})
	return strings.Join(texts, "\n"), true
}

// cancel stops the running turn and returns what is still queued to the draft.
func (c *turnController) cancel() {
	c.mu.Lock()
	current := c.current
	c.mu.Unlock()
	if current != nil {
		current.Cancel()
	}
	c.drainToDraft()
}

// drainToDraft clears both queues and appends their messages to the draft so
// nothing queued is lost to a cancel or a failed turn.
func (c *turnController) drainToDraft() {
	c.mu.Lock()
	items := c.order
	c.order = nil
	c.mu.Unlock()
	c.steering.Clear()
	c.followUp.Clear()
	if len(items) == 0 {
		return
	}
	texts := make([]string, 0, len(items))
	for _, item := range items {
		texts = append(texts, item.text)
	}
	c.store.Update(func(st *state.State) {
		st.Queue = nil
		joined := strings.Join(texts, "\n")
		if st.Draft == "" {
			st.Draft = joined
			return
		}
		st.Draft += "\n" + joined
	})
	c.emitQueue(events.EventQueueCleared, payload.QueuePayload{})
}

// delivered records that the agent injected a queued message into the
// conversation.
func (c *turnController) delivered(mode, text string) {
	c.mu.Lock()
	for i, item := range c.order {
		if item.text == text {
			c.order = append(c.order[:i], c.order[i+1:]...)
			break
		}
	}
	c.mu.Unlock()
	state.DeliverQueued(c.store, text)
	c.emitQueue(events.EventQueueDelivered, payload.QueuePayload{Text: text, Mode: mode})
}

// startTurn runs one turn on its own goroutine. Automatic compaction runs
// before the turn's first request on the same goroutine, never on the render
// goroutine, so the model sees the summarized transcript.
func (c *turnController) startTurn(prompt string) {
	hooks := turnHooks{
		Steering:    c.steering,
		FollowUp:    c.followUp,
		OnDelivered: c.delivered,
		Seq:         c.seq,
		OnAgent: func(a *agent.Agent) {
			c.mu.Lock()
			c.current = a
			c.mu.Unlock()
		},
		OnUsage: func(usage *transport.Usage, contextWindow int) {
			state.UpdateUsage(c.store, usage, contextWindow)
		},
	}
	ranch.Go(func() {
		if store := c.app.activeStore(); store != nil && c.app.compactionDue(store) {
			_, _ = c.app.compactActiveSession(c.ctx, payload.ReasonThreshold)
		}
		err := c.run(c.ctx, prompt, discardTurnOutput{}, hooks)
		c.finishTurn(err)
	})
}

// finishTurn releases the turn. A failed or canceled turn returns leftover
// messages to the draft; leftovers after a clean turn (a follow-up queued as
// the loop stopped) start the next turn.
func (c *turnController) finishTurn(err error) {
	if err != nil {
		c.drainToDraft()
		c.mu.Lock()
		c.current = nil
		c.busy = false
		c.mu.Unlock()
		return
	}
	c.mu.Lock()
	c.current = nil
	next, mode := c.popNext()
	c.busy = false
	restart := next != ""
	if restart {
		c.busy = true
	}
	c.mu.Unlock()
	if !restart {
		return
	}
	state.DeliverQueued(c.store, next)
	c.emitQueue(events.EventQueueDelivered, payload.QueuePayload{Text: next, Mode: mode})
	c.startTurn(next)
}

// popNext removes the oldest queued message, in enqueue order, and returns
// it with its mode. The caller holds c.mu.
func (c *turnController) popNext() (text, mode string) {
	if len(c.order) == 0 {
		return "", ""
	}
	item := c.order[0]
	queue := c.steering
	if item.mode == payload.ModeFollowUp {
		queue = c.followUp
	}
	text, ok := queue.Pop()
	if !ok {
		return "", ""
	}
	c.order = c.order[1:]
	return text, item.mode
}

func (c *turnController) emitQueue(key string, ev payload.QueuePayload) {
	if c.app.bus == nil {
		return
	}
	_ = c.app.bus.Emit(key, ev)
}

func queueRejection(err error) string {
	switch {
	case errors.Is(err, agent.ErrMessageTooLarge):
		return "message is too large to queue"
	case errors.Is(err, agent.ErrQueueFull):
		return "queue is full"
	default:
		return "could not queue message"
	}
}
