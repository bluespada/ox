package agent

import (
	"slices"
	"sync/atomic"
)

// Queue modes a queued message can carry.
const (
	ModeSteer    = "steer"
	ModeFollowUp = "followup"
)

// OrderedItem is one queued message and the mode it was queued with.
type OrderedItem struct {
	Mode string
	Text string
}

type orderData []OrderedItem

// OrderedQueue keeps the steering and follow-up queues in one global
// enqueue order, so delivery and flush match the order the user sent them.
// It is safe for concurrent use and takes no locks.
type OrderedQueue struct {
	steering *Queue
	followUp *Queue
	order    atomic.Pointer[orderData]
}

// NewOrderedQueue builds the ordered queue over two queues with the given
// modes and limits.
func NewOrderedQueue(steeringMode, followUpMode QueueMode, maxItems, maxItemBytes, maxBytes int) *OrderedQueue {
	return &OrderedQueue{
		steering: NewQueue(steeringMode, maxItems, maxItemBytes, maxBytes),
		followUp: NewQueue(followUpMode, maxItems, maxItemBytes, maxBytes),
	}
}

// Steering returns the steering queue the agent drains before every request.
func (q *OrderedQueue) Steering() *Queue { return q.steering }

// FollowUp returns the follow-up queue the agent drains at the end of a turn.
func (q *OrderedQueue) FollowUp() *Queue { return q.followUp }

func (q *OrderedQueue) queueFor(mode string) *Queue {
	if mode == ModeFollowUp {
		return q.followUp
	}
	return q.steering
}

func (q *OrderedQueue) load() []OrderedItem {
	if p := q.order.Load(); p != nil {
		return *p
	}
	return nil
}

func (q *OrderedQueue) store(items []OrderedItem) {
	next := orderData(items)
	q.order.Store(&next)
}

// Enqueue appends text in mode. A rejected message is not recorded in the
// order and returns the queue's error.
func (q *OrderedQueue) Enqueue(text, mode string) error {
	if mode != ModeFollowUp {
		mode = ModeSteer
	}
	if err := q.queueFor(mode).Enqueue(text); err != nil {
		return err
	}
	for {
		cur := q.order.Load()
		items := append([]OrderedItem(nil), q.load()...)
		items = append(items, OrderedItem{Mode: mode, Text: text})
		next := orderData(items)
		if q.order.CompareAndSwap(cur, &next) {
			return nil
		}
	}
}

// PopNext removes the oldest queued message in enqueue order and returns it.
// An ordered entry whose message already left its queue, as after a drain
// that was not yet reported through Delivered, is skipped.
func (q *OrderedQueue) PopNext() (OrderedItem, bool) {
	for {
		cur := q.order.Load()
		items := q.load()
		idx := -1
		for i, item := range items {
			if slices.Contains(q.queueFor(item.Mode).Snapshot(), item.Text) {
				idx = i
				break
			}
		}
		if idx < 0 {
			return OrderedItem{}, false
		}
		item := items[idx]
		rest := append(append([]OrderedItem(nil), items[:idx]...), items[idx+1:]...)
		next := orderData(rest)
		if q.order.CompareAndSwap(cur, &next) {
			_, _ = q.queueFor(item.Mode).Pop()
			return item, true
		}
	}
}

// Delivered forgets the oldest ordered entry matching text, recorded when the
// agent injected the queued message into the conversation.
func (q *OrderedQueue) Delivered(text string) {
	for {
		cur := q.order.Load()
		items := q.load()
		found := false
		for i, item := range items {
			if item.Text != text {
				continue
			}
			rest := append(append([]OrderedItem(nil), items[:i]...), items[i+1:]...)
			next := orderData(rest)
			if q.order.CompareAndSwap(cur, &next) {
				return
			}
			found = true
			break
		}
		if !found {
			return
		}
	}
}

// Flush clears the order and both queues and returns the messages oldest
// first.
func (q *OrderedQueue) Flush() []OrderedItem {
	items := append([]OrderedItem(nil), q.load()...)
	q.store(nil)
	q.steering.Clear()
	q.followUp.Clear()
	return items
}

func (q *OrderedQueue) Snapshot() []string {
	items := q.load()
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Text)
	}
	return out
}

// Len reports how many messages are queued in enqueue order.
func (q *OrderedQueue) Len() int { return len(q.load()) }
