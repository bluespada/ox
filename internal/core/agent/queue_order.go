package agent

import "sync"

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

// OrderedQueue keeps the steering and follow-up queues in one global
// enqueue order, so delivery and flush match the order the user sent them.
// It is safe for concurrent use.
type OrderedQueue struct {
	mu       sync.Mutex
	steering *Queue
	followUp *Queue
	order    []OrderedItem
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

// Enqueue appends text in mode. A rejected message is not recorded in the
// order and returns the queue's error.
func (q *OrderedQueue) Enqueue(text, mode string) error {
	if mode != ModeFollowUp {
		mode = ModeSteer
	}
	if err := q.queueFor(mode).Enqueue(text); err != nil {
		return err
	}
	q.mu.Lock()
	q.order = append(q.order, OrderedItem{Mode: mode, Text: text})
	q.mu.Unlock()
	return nil
}

// PopNext removes the oldest queued message in enqueue order and returns it.
func (q *OrderedQueue) PopNext() (OrderedItem, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, item := range q.order {
		if _, ok := q.queueFor(item.Mode).Pop(); !ok {
			continue
		}
		q.order = append(q.order[:i], q.order[i+1:]...)
		return item, true
	}
	return OrderedItem{}, false
}

// Delivered forgets the oldest ordered entry matching text, recorded when the
// agent injected the queued message into the conversation.
func (q *OrderedQueue) Delivered(text string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, item := range q.order {
		if item.Text == text {
			q.order = append(q.order[:i], q.order[i+1:]...)
			return
		}
	}
}

// Flush clears the order and both queues and returns the messages oldest
// first.
func (q *OrderedQueue) Flush() []OrderedItem {
	q.mu.Lock()
	items := q.order
	q.order = nil
	q.mu.Unlock()
	q.steering.Clear()
	q.followUp.Clear()
	return items
}

// Len reports how many messages are queued in enqueue order.
func (q *OrderedQueue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.order)
}
