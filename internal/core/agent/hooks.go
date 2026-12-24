package agent

import (
	"context"
	"sync/atomic"

	"github.com/bluespada/ox/internal/schema/transport"
)

// Emitter publishes agent lifecycle events by name. event carries a payload
// type defined in this package; the app maps it to the bus payload.
type Emitter interface {
	Emit(name string, event any)
}

// QueueEvent is the payload for queue lifecycle events: the text, its mode
// ("steer" or "followup"), and the rejection reason when dropped.
type QueueEvent struct {
	Text   string
	Mode   string
	Reason string
}

// Observer receives controller changes so a view can mirror them. Each method
// is called synchronously; an implementation must not call back into the
// controller.
type Observer interface {
	Submitted(prompt string)
	Enqueued(text, mode string)
	Delivered(text string)
	Noted(text string)
	QueueCleared()
	// DraftAppend appends text to the composer draft with a newline join.
	DraftAppend(text string)
	Usage(usage *transport.Usage, contextWindow int)
}

// Hooks connect one turn to the steering and follow-up queues and to the
// callbacks the app supplies. Nil fields disable the hook.
type Hooks struct {
	Steering    *Queue
	FollowUp    *Queue
	OnDelivered func(mode, text string)
	OnAgent     func(*Agent)
	// OnUsage receives each response's usage with the selected model's
	// context window, so the status line can show the context and spend.
	OnUsage func(usage *transport.Usage, contextWindow int)
	// Seq numbers the turn's events so a listener subscribed to several
	// event names can restore the order the turn produced them in.
	Seq *Seq
}

// TurnFunc runs one turn for prompt and reports its error.
type TurnFunc func(ctx context.Context, prompt string, hooks Hooks) error

// Seq numbers published events across turns so a listener subscribed to
// several event names can restore the order a turn produced them in.
type Seq struct {
	n atomic.Uint64
}

// Next returns the next sequence number.
func (s *Seq) Next() uint64 { return s.n.Add(1) }
