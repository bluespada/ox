package agent

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/bluespada/ox/internal/core/state"
	"github.com/bluespada/ox/internal/protocol"
)

// EmitFunc publishes one controller event by name. event is a QueueEvent, so
// the app maps it to its bus payload and fills the agent ID.
type EmitFunc func(topic protocol.Topic, event any)

// Controller owns one agent's turn state machine. All state lives in the
// actor it runs, and every transition is a message applied on the owner
// goroutine, so no state field is guarded by a mutex.
type Controller struct {
	ctx     context.Context
	actor   *state.Actor[State, Message]
	queue   *OrderedQueue
	turn    atomic.Pointer[TurnFunc]
	emit    EmitFunc
	observe Observer
	seq     *Seq
	gate    atomic.Pointer[func() bool]

	current atomic.Pointer[Agent]
	runDone chan struct{}
	close   sync.Once
	closed  atomic.Bool
}

// ControllerOptions configures a Controller. Emit and Observe may be nil.
type ControllerOptions struct {
	ID       ID
	ParentID ID
	Context  context.Context
	Capacity int
	Queue    *OrderedQueue
	Turn     TurnFunc
	Emit     EmitFunc
	Observe  Observer
	Gate     func() bool
}

// NewController builds a controller and starts its owner loop on opts.Context.
func NewController(opts *ControllerOptions) *Controller {
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	queue := opts.Queue
	if queue == nil {
		queue = NewOrderedQueue(QueueOneAtATime, QueueOneAtATime, 0, 0, 0)
	}
	c := &Controller{
		ctx:     ctx,
		queue:   queue,
		emit:    opts.Emit,
		observe: opts.Observe,
		seq:     &Seq{},
		runDone: make(chan struct{}),
	}
	c.setTurn(opts.Turn)
	c.setGate(opts.Gate)
	initial := State{ID: opts.ID, ParentID: opts.ParentID, Queue: queue}
	actor, err := NewActor(&initial, opts.Capacity, func(s *State, m Message) {
		c.exec(Apply(s, m))
	})
	if err != nil {
		panic(err)
	}
	c.actor = actor
	go func() {
		defer close(c.runDone)
		_ = actor.Run(ctx)
	}()
	return c
}

// Run is the owner loop; NewController starts it. Calling it again blocks
// until the actor stops.
func (c *Controller) Run(context.Context) error {
	<-c.runDone
	return nil
}

// Queue returns the ordered queue the controller drains.
func (c *Controller) Queue() *OrderedQueue { return c.queue }

// Seq returns the event sequence shared across turns.
func (c *Controller) Seq() *Seq { return c.seq }

// Busy reports whether a turn is running.
func (c *Controller) Busy() bool {
	busy := false
	_ = read(c.actor, func(s *State) { busy = s.Status == StatusBusy })
	return busy
}

// State runs fn with a copy of the live state for observation.
func (c *Controller) State(fn func(State)) {
	_ = read(c.actor, func(s *State) {
		if fn != nil {
			fn(*s)
		}
	})
}

// setTurn replaces the turn function; nil runs an empty turn.
func (c *Controller) setTurn(turn TurnFunc) { c.turn.Store(&turn) }

// setGate replaces the turn-start gate; nil always allows a turn.
func (c *Controller) setGate(gate func() bool) {
	if gate == nil {
		gate = func() bool { return true }
	}
	c.gate.Store(&gate)
}

func (c *Controller) gateAllows() bool {
	gate := c.gate.Load()
	return gate == nil || (*gate)()
}

func (c *Controller) send(m Message) {
	if c.closed.Load() {
		return
	}
	for {
		err := c.actor.Send(m)
		if err == nil || errors.Is(err, state.ErrClosed) {
			return
		}
		runtime.Gosched()
	}
}

// Submit starts a turn when idle, or queues the message as steering when a
// turn runs or cannot start.
func (c *Controller) Submit(prompt string) {
	c.send(SubmitMsg{Prompt: prompt, Allowed: c.gateAllows()})
}

// Enqueue appends prompt in mode, or records the rejection when the queue
// refuses it.
func (c *Controller) Enqueue(prompt, mode string) {
	c.send(EnqueueMsg{Text: prompt, Mode: mode})
}

// Flush restores every queued message, oldest first, and reports the joined
// text to put back in the composer draft.
func (c *Controller) Flush() (string, bool) {
	reply := make(chan flushedQueue, 1)
	c.send(FlushMsg{Reply: reply})
	select {
	case got := <-reply:
		return got.Text, got.OK
	case <-c.runDone:
		return "", false
	}
}

// Cancel stops the running turn and returns what is still queued to the
// draft.
func (c *Controller) Cancel() {
	done := make(chan struct{})
	c.send(CancelMsg{Done: done})
	select {
	case <-done:
	case <-c.runDone:
	}
}

// Delivered records that the agent injected a queued message into the
// conversation.
func (c *Controller) Delivered(mode, text string) {
	c.send(DeliveredMsg{Mode: mode, Text: text})
}

// FinishTurn releases the turn. A failed or canceled turn returns leftover
// messages to the draft; leftovers after a clean turn start the next turn.
func (c *Controller) FinishTurn(err error) {
	c.send(TurnEndMsg{Err: err})
}

// Close stops the owner loop after draining accepted messages.
func (c *Controller) Close() {
	c.close.Do(func() {
		logScope.Infof("controller close")
		c.closed.Store(true)
		c.actor.Close()
		<-c.runDone
	})
}

func (c *Controller) exec(actions []Action) {
	for _, action := range actions {
		switch a := action.(type) {
		case StartTurn:
			c.startTurn(a.Prompt)
		case StopTurn:
			if current := c.current.Load(); current != nil {
				current.Cancel()
			}
		case Emit:
			if c.emit != nil {
				c.emit(a.Name, a.Event)
			}
		case Notify:
			c.notify(a)
		case DraftAppend:
			if c.observe != nil {
				c.observe.DraftAppend(a.Text)
			}
		case ObserveUsage:
			if c.observe != nil {
				c.observe.Usage(a.Usage, a.ContextWindow)
			}
		case CompleteCancel:
			close(a.Done)
		}
	}
}

func (c *Controller) notify(n Notify) {
	if c.observe == nil {
		return
	}
	switch n.Kind {
	case NotifySubmitted:
		c.observe.Submitted(n.Text)
	case NotifyEnqueued:
		c.observe.Enqueued(n.Text, n.Mode)
	case NotifyDelivered:
		c.observe.Delivered(n.Text)
	case NotifyNoted:
		c.observe.Noted(n.Text)
	case NotifyQueueCleared:
		c.observe.QueueCleared()
	}
}

func (c *Controller) startTurn(prompt string) {
	logScope.Infof("controller turn start chars=%d", len(prompt))
	hooks := Hooks{
		Steering:    c.queue.Steering(),
		FollowUp:    c.queue.FollowUp(),
		OnDelivered: c.Delivered,
		Seq:         c.seq,
		OnAgent:     func(a *Agent) { c.current.Store(a) },
		OnUsage: func(usage *protocol.Usage, contextWindow int) {
			c.send(UsageMsg{Usage: usage, ContextWindow: contextWindow})
		},
	}
	turn := c.turn.Load()
	ctx := c.ctx
	go func() {
		var err error
		if turn != nil {
			err = (*turn)(ctx, prompt, hooks)
		}
		c.current.Store(nil)
		c.FinishTurn(err)
	}()
}
