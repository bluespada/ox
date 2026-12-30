package state

import "github.com/bluespada/ranch"

// QueueState is the prompts waiting behind the running turn, oldest first.
// The agent publishes the whole list on every change, so a client never
// reconciles deltas.
type QueueState struct {
	Items []string
}

// Queue is the package-level store the queue widget reads.
var Queue = ranch.NewStore(QueueState{})
