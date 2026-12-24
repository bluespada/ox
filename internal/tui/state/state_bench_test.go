package state

import (
	"fmt"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
)

// benchToolResult is a 50KB result, the DefaultMaxOutputChars budget of a tool
// before the store keeps only its summary.
var benchToolResult = strings.Repeat("line of tool output\n", 2500)

// BenchmarkReducerToolResultFold measures folding one tool end event with a
// 50KB result, covering the resultSummary cap that keeps the store write small.
func BenchmarkReducerToolResultFold(b *testing.B) {
	store := New(State{})
	r := NewReducer(store)
	seq := uint64(0)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		seq++
		r.Apply(payload.TurnEvent{Seq: seq, Type: events.EventToolCallStart, Name: "shell"})
		seq++
		r.Apply(payload.TurnEvent{Seq: seq, Type: events.EventToolCallEnd, Name: "shell", Result: benchToolResult})
	}
}

// BenchmarkReducerBacklogBurst measures applying 64 ready events at once,
// covering the foldBatch splits across store Updates.
func BenchmarkReducerBacklogBurst(b *testing.B) {
	store := New(State{})
	r := NewReducer(store)
	seq := uint64(0)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		base := seq + 2
		// Hold the first seq so the remaining 63 land as one ready burst.
		r.Apply(payload.TurnEvent{Seq: base + 1, Type: events.EventTextDelta, Text: "x"})
		for j := uint64(2); j < 64; j++ {
			r.Apply(payload.TurnEvent{Seq: base + j, Type: events.EventTextDelta, Text: fmt.Sprintf("x%d", j)})
		}
		r.Apply(payload.TurnEvent{Seq: base, Type: events.EventTextDelta, Text: "x"})
		seq += 64
	}
}
