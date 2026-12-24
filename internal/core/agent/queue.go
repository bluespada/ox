package agent

import (
	"errors"
	"sync/atomic"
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

// queueData is an immutable snapshot of the queue contents. Every mutation
// swaps in a fresh snapshot with a CAS, so producers take no lock.
type queueData struct {
	mode  QueueMode
	items []string
	bytes int
}

// Queue is a bounded FIFO of user messages shared by the app and the agent
// loop. It is safe for concurrent use and takes no locks.
type Queue struct {
	maxItems     int
	maxItemBytes int
	maxBytes     int
	data         atomic.Pointer[queueData]
}

// NewQueue returns a queue with the given mode and limits. Zero limits mean
// unbounded; an empty or unknown mode means QueueOneAtATime.
func NewQueue(mode QueueMode, maxItems, maxItemBytes, maxBytes int) *Queue {
	q := &Queue{maxItems: maxItems, maxItemBytes: maxItemBytes, maxBytes: maxBytes}
	q.data.Store(&queueData{mode: normalizeMode(mode)})
	return q
}

func normalizeMode(mode QueueMode) QueueMode {
	if mode == QueueAll {
		return QueueAll
	}
	return QueueOneAtATime
}

func (q *Queue) load() *queueData {
	if d := q.data.Load(); d != nil {
		return d
	}
	return &queueData{mode: QueueOneAtATime}
}

// SetMode replaces the drain mode.
func (q *Queue) SetMode(mode QueueMode) {
	for {
		d := q.load()
		next := &queueData{mode: normalizeMode(mode), items: d.items, bytes: d.bytes}
		if q.data.CompareAndSwap(d, next) {
			return
		}
	}
}

// Enqueue appends text to the queue. It rejects empty messages, messages over
// the per-item limit, and a queue that would exceed its item or byte limit.
func (q *Queue) Enqueue(text string) error {
	if text == "" {
		return ErrEmptyMessage
	}
	for {
		d := q.load()
		n := len(text)
		if q.maxItemBytes > 0 && n > q.maxItemBytes {
			return ErrMessageTooLarge
		}
		if q.maxItems > 0 && len(d.items) >= q.maxItems {
			return ErrQueueFull
		}
		if q.maxBytes > 0 && d.bytes+n > q.maxBytes {
			return ErrQueueFull
		}
		items := make([]string, len(d.items)+1)
		copy(items, d.items)
		items[len(d.items)] = text
		next := &queueData{mode: d.mode, items: items, bytes: d.bytes + n}
		if q.data.CompareAndSwap(d, next) {
			return nil
		}
	}
}

// swap replaces the snapshot when it still holds the one read, reporting
// whether the swap happened and the slice the caller took out of it.
func (q *Queue) swap(compute func(d *queueData) (*queueData, bool)) bool {
	for {
		d := q.load()
		next, ok := compute(d)
		if !ok {
			return false
		}
		if q.data.CompareAndSwap(d, next) {
			return true
		}
	}
}

// Drain removes and returns the messages due at this boundary according to
// the drain mode.
func (q *Queue) Drain() []string {
	var out []string
	q.swap(func(d *queueData) (*queueData, bool) {
		if len(d.items) == 0 {
			return nil, false
		}
		n := 1
		if d.mode == QueueAll {
			n = len(d.items)
		}
		out = append([]string(nil), d.items[:n]...)
		rest := append([]string(nil), d.items[n:]...)
		bytes := d.bytes
		for _, item := range out {
			bytes -= len(item)
		}
		return &queueData{mode: d.mode, items: rest, bytes: bytes}, true
	})
	return out
}

// Pop removes and returns the oldest queued message regardless of the drain
// mode, for starting the next turn.
func (q *Queue) Pop() (string, bool) {
	var text string
	ok := q.swap(func(d *queueData) (*queueData, bool) {
		if len(d.items) == 0 {
			return nil, false
		}
		text = d.items[0]
		rest := append([]string(nil), d.items[1:]...)
		return &queueData{mode: d.mode, items: rest, bytes: d.bytes - len(text)}, true
	})
	return text, ok
}

// DequeueLast removes and returns the newest queued message.
func (q *Queue) DequeueLast() (string, bool) {
	var text string
	ok := q.swap(func(d *queueData) (*queueData, bool) {
		if len(d.items) == 0 {
			return nil, false
		}
		last := len(d.items) - 1
		text = d.items[last]
		rest := append([]string(nil), d.items[:last]...)
		return &queueData{mode: d.mode, items: rest, bytes: d.bytes - len(text)}, true
	})
	return text, ok
}

// Clear removes every queued message and returns them oldest first.
func (q *Queue) Clear() []string {
	var out []string
	q.swap(func(d *queueData) (*queueData, bool) {
		if len(d.items) == 0 {
			return nil, false
		}
		out = append([]string(nil), d.items...)
		return &queueData{mode: d.mode}, true
	})
	return out
}

// Len reports the number of queued messages.
func (q *Queue) Len() int { return len(q.load().items) }

// Snapshot returns a copy of the queued messages, oldest first.
func (q *Queue) Snapshot() []string { return append([]string(nil), q.load().items...) }
