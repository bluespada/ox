package config

import "fmt"

// QueueMode says how many queued messages drain at one delivery boundary.
type QueueMode string

const (
	// QueueOneAtATime delivers the oldest queued message and leaves the rest
	// queued. It is the default.
	QueueOneAtATime QueueMode = "one-at-a-time"
	// QueueAll delivers every queued message at once.
	QueueAll QueueMode = "all"
)

// Default queue bounds, matching pi's modes and fx's limits.
const (
	DefaultMaxQueueItems    = 64
	DefaultMaxQueueItemSize = 64 * 1024
	DefaultMaxQueueBytes    = 1024 * 1024
)

// Queue configures the steering and follow-up queues. Nil fields use the
// defaults.
type Queue struct {
	SteeringMode QueueMode `json:"steeringMode,omitempty"`
	FollowUpMode QueueMode `json:"followUpMode,omitempty"`
	MaxItems     int       `json:"maxItems,omitempty"`
	MaxItemBytes int       `json:"maxItemBytes,omitempty"`
	MaxBytes     int       `json:"maxBytes,omitempty"`
}

// DefaultQueueSettings returns the default drain modes and limits for the
// steering and follow-up queues.
func DefaultQueueSettings() (steering, followUp QueueMode, maxItems, maxItemBytes, maxBytes int) {
	return QueueOneAtATime, QueueOneAtATime, DefaultMaxQueueItems, DefaultMaxQueueItemSize, DefaultMaxQueueBytes
}

func (q *Queue) validate() error {
	if q == nil {
		return nil
	}
	for _, mode := range []QueueMode{q.SteeringMode, q.FollowUpMode} {
		switch mode {
		case "", QueueOneAtATime, QueueAll:
		default:
			return fmt.Errorf("%w: unknown queue mode %q", ErrInvalidSettings, mode)
		}
	}
	if q.MaxItems < 0 || q.MaxItemBytes < 0 || q.MaxBytes < 0 {
		return fmt.Errorf("%w: negative queue limit", ErrInvalidSettings)
	}
	return nil
}
