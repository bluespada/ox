package agent

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/transport"
)

// EmitFunc publishes one controller event by name. event is a QueueEvent, so
// the app maps it to its bus payload and fills the agent ID.
type EmitFunc func(name string, event any)

// Controller owns one agent's active turn and the steering and follow-up
// queues. It lives for the whole session, unlike the per-turn Agent it hands
// to the turn function, so a queued message outlives one turn. It is safe for
// concurrent use.
type Controller struct {
	ctx     context.Context
	queue   *OrderedQueue
	spawn   func(func())
	turn    TurnFunc
	emit    EmitFunc
	observe Observer
	seq     *Seq
	// gate reports whether a turn may start; a false result leaves the
	// prompt queued instead of starting it.
	gate func() bool

	mu      sync.Mutex
	busy    bool
	current *Agent
}

// ControllerOptions configures a Controller. Spawn runs a turn on its own
// goroutine; nil uses go. Emit and Observe may be nil.
type ControllerOptions struct {
	Context context.Context
	Queue   *OrderedQueue
	Spawn   func(func())
	Turn    TurnFunc
	Emit    EmitFunc
	Observe Observer
	Gate    func() bool
}

// NewController builds a controller with an empty queue.
func NewController(opts ControllerOptions) *Controller {
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	queue := opts.Queue
	if queue == nil {
		queue = NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 0, 0, 0)
	}
	spawn := opts.Spawn
	if spawn == nil {
		spawn = func(fn func()) { go fn() }
	}
	return &Controller{
		ctx:     ctx,
		queue:   queue,
		spawn:   spawn,
		turn:    opts.Turn,
		emit:    opts.Emit,
		observe: opts.Observe,
		seq:     &Seq{},
		gate:    opts.Gate,
	}
}

// Queue returns the ordered queue the controller drains.
func (c *Controller) Queue() *OrderedQueue { return c.queue }

// Seq returns the event sequence shared across turns.
func (c *Controller) Seq() *Seq { return c.seq }

// Busy reports whether a turn is running.
func (c *Controller) Busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.busy
}

// Submit starts a turn when idle, or queues the message as steering when a
// turn runs or cannot start.
func (c *Controller) Submit(prompt string) {
	c.emitEvent(events.EventInputSubmit, QueueEvent{Text: prompt, Mode: ModeSteer})
	if c.Begin(prompt) {
		return
	}
	c.Enqueue(prompt, ModeSteer)
}

// Begin starts a turn for prompt when the controller is idle and the gate
// allows it.
func (c *Controller) Begin(prompt string) bool {
	c.mu.Lock()
	if c.busy || (c.gate != nil && !c.gate()) {
		c.mu.Unlock()
		return false
	}
	c.busy = true
	c.mu.Unlock()
	c.notifySubmitted(prompt)
	c.startTurn(prompt)
	return true
}

// Enqueue appends prompt in mode, or records the rejection when the queue
// refuses it.
func (c *Controller) Enqueue(prompt, mode string) {
	if err := c.queue.Enqueue(prompt, mode); err != nil {
		reason := rejectionReason(err)
		c.notifyNoted(reason)
		c.emitEvent(events.EventQueueDropped, QueueEvent{Text: prompt, Mode: mode, Reason: reason})
		return
	}
	c.notifyEnqueued(prompt, mode)
	c.emitEvent(events.EventQueueEnqueued, QueueEvent{Text: prompt, Mode: mode})
}

// Flush restores every queued message, oldest first, and reports the joined
// text to put back in the composer draft.
func (c *Controller) Flush() (string, bool) {
	items := c.queue.Flush()
	if len(items) == 0 {
		return "", false
	}
	texts := make([]string, 0, len(items))
	for _, item := range items {
		texts = append(texts, item.Text)
	}
	c.notifyQueueCleared()
	c.emitEvent(events.EventQueueCleared, QueueEvent{})
	return strings.Join(texts, "\n"), true
}

// Cancel stops the running turn and returns what is still queued to the
// draft.
func (c *Controller) Cancel() {
	c.mu.Lock()
	current := c.current
	c.mu.Unlock()
	if current != nil {
		current.Cancel()
	}
	c.DrainToDraft()
}

// DrainToDraft clears the queues and appends their messages to the draft, so
// nothing queued is lost to a cancel or a failed turn.
func (c *Controller) DrainToDraft() {
	items := c.queue.Flush()
	if len(items) == 0 {
		return
	}
	texts := make([]string, 0, len(items))
	for _, item := range items {
		texts = append(texts, item.Text)
	}
	c.notifyDraftAppend(strings.Join(texts, "\n"))
	c.notifyQueueCleared()
	c.emitEvent(events.EventQueueCleared, QueueEvent{})
}

// Delivered records that the agent injected a queued message into the
// conversation.
func (c *Controller) Delivered(mode, text string) {
	c.queue.Delivered(text)
	c.notifyDelivered(text)
	c.emitEvent(events.EventQueueDelivered, QueueEvent{Text: text, Mode: mode})
}

// FinishTurn releases the turn. A failed or canceled turn returns leftover
// messages to the draft; leftovers after a clean turn start the next turn.
func (c *Controller) FinishTurn(err error) {
	if err != nil {
		c.DrainToDraft()
		c.mu.Lock()
		c.current = nil
		c.busy = false
		c.mu.Unlock()
		return
	}
	c.mu.Lock()
	c.current = nil
	next, ok := c.queue.PopNext()
	c.busy = ok
	c.mu.Unlock()
	if !ok {
		return
	}
	c.notifyDelivered(next.Text)
	c.emitEvent(events.EventQueueDelivered, QueueEvent{Text: next.Text, Mode: next.Mode})
	c.startTurn(next.Text)
}

func (c *Controller) startTurn(prompt string) {
	hooks := Hooks{
		Steering:    c.queue.Steering(),
		FollowUp:    c.queue.FollowUp(),
		OnDelivered: c.Delivered,
		Seq:         c.seq,
		OnAgent: func(a *Agent) {
			c.mu.Lock()
			c.current = a
			c.mu.Unlock()
		},
		OnUsage: c.notifyUsage,
	}
	c.spawn(func() {
		c.FinishTurn(c.turn(c.ctx, prompt, hooks))
	})
}

func (c *Controller) emitEvent(name string, event QueueEvent) {
	if c.emit != nil {
		c.emit(name, event)
	}
}

func (c *Controller) notifySubmitted(prompt string) {
	if c.observe != nil {
		c.observe.Submitted(prompt)
	}
}

func (c *Controller) notifyEnqueued(text, mode string) {
	if c.observe != nil {
		c.observe.Enqueued(text, mode)
	}
}

func (c *Controller) notifyDelivered(text string) {
	if c.observe != nil {
		c.observe.Delivered(text)
	}
}

func (c *Controller) notifyNoted(text string) {
	if c.observe != nil {
		c.observe.Noted(text)
	}
}

func (c *Controller) notifyQueueCleared() {
	if c.observe != nil {
		c.observe.QueueCleared()
	}
}

func (c *Controller) notifyDraftAppend(text string) {
	if c.observe != nil {
		c.observe.DraftAppend(text)
	}
}

func (c *Controller) notifyUsage(usage *transport.Usage, contextWindow int) {
	if c.observe != nil {
		c.observe.Usage(usage, contextWindow)
	}
}

func rejectionReason(err error) string {
	switch {
	case errors.Is(err, ErrMessageTooLarge):
		return "message is too large to queue"
	case errors.Is(err, ErrQueueFull):
		return "queue is full"
	default:
		return "could not queue message"
	}
}
