package agent

import (
	"errors"
	"sync"
)

// ErrEmptyMessage reports an empty queued message.
var ErrEmptyMessage = errors.New("agent: empty message")

// ErrMessageTooLarge reports a message past the queue's per-item byte limit.
var ErrMessageTooLarge = errors.New("agent: message too large")

// ErrQueueFull reports a queue at its item or total byte limit.
var ErrQueueFull = errors.New("agent: queue full")

// QueueMode says how many queued messages drain at one delivery boundary.
type QueueMode string

const (
	// QueueOneAtATime drains the oldest message and leaves the rest queued.
	QueueOneAtATime QueueMode = "one-at-a-time"
	// QueueAll drains every queued message at once.
	QueueAll QueueMode = "all"
)

// Queue is a bounded FIFO of user messages shared by the app and the agent
// loop. It is safe for concurrent use.
type Queue struct {
	mu           sync.Mutex
	mode         QueueMode
	items        []string
	drained      []string
	bytes        int
	maxItems     int
	maxItemBytes int
	maxBytes     int
}

// NewQueue returns a queue with the given mode and limits. Zero limits mean
// unbounded; an empty or unknown mode means QueueOneAtATime.
func NewQueue(mode QueueMode, maxItems, maxItemBytes, maxBytes int) *Queue {
	if mode != QueueAll {
		mode = QueueOneAtATime
	}
	return &Queue{
		mode:         mode,
		maxItems:     maxItems,
		maxItemBytes: maxItemBytes,
		maxBytes:     maxBytes,
	}
}

// SetMode replaces the drain mode.
func (q *Queue) SetMode(mode QueueMode) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if mode == QueueAll {
		q.mode = QueueAll
		return
	}
	q.mode = QueueOneAtATime
}

// Enqueue appends text to the queue. It rejects empty messages, messages over
// the per-item limit, and a queue that would exceed its item or byte limit.
func (q *Queue) Enqueue(text string) error {
	if text == "" {
		return ErrEmptyMessage
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	n := len(text)
	if q.maxItemBytes > 0 && n > q.maxItemBytes {
		return ErrMessageTooLarge
	}
	if q.maxItems > 0 && len(q.items) >= q.maxItems {
		return ErrQueueFull
	}
	if q.maxBytes > 0 && q.bytes+n > q.maxBytes {
		return ErrQueueFull
	}
	q.items = append(q.items, text)
	q.bytes += n
	return nil
}

// Drain removes and returns the messages due at this boundary according to
// the drain mode. The returned slice is reused by the queue: it stays valid
// until the next Drain, DequeueLast, or Clear.
func (q *Queue) Drain() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return nil
	}
	n := 1
	if q.mode == QueueAll {
		n = len(q.items)
	}
	q.drained = append(q.drained[:0], q.items[:n]...)
	out := q.drained
	for _, item := range out {
		q.bytes -= len(item)
	}
	remaining := copy(q.items, q.items[n:])
	clear(q.items[remaining:])
	q.items = q.items[:remaining]
	return out
}

// Pop removes and returns the oldest queued message regardless of the drain
// mode, for starting the next turn.
func (q *Queue) Pop() (string, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return "", false
	}
	text := q.items[0]
	remaining := copy(q.items, q.items[1:])
	clear(q.items[remaining:])
	q.items = q.items[:remaining]
	q.bytes -= len(text)
	return text, true
}

// DequeueLast removes and returns the newest queued message.
func (q *Queue) DequeueLast() (string, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return "", false
	}
	last := len(q.items) - 1
	text := q.items[last]
	q.items[last] = ""
	q.items = q.items[:last]
	q.bytes -= len(text)
	return text, true
}

// Clear removes every queued message and returns them oldest first.
func (q *Queue) Clear() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.items
	q.items = nil
	q.bytes = 0
	return out
}

// Len reports the number of queued messages.
func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

// Snapshot returns a copy of the queued messages, oldest first.
func (q *Queue) Snapshot() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]string(nil), q.items...)
}
