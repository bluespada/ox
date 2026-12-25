package state

import (
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldReplaceTurnTokensPerRequestNotSumThem(t *testing.T) {
	store := New(State{})
	Submit(store, "hi")

	UpdateUsage(store, &transport.Usage{Input: 100, Output: 20}, 0)
	UpdateUsage(store, &transport.Usage{Input: 250, CacheRead: 50, Output: 80}, 0)

	status := store.Get().Status
	if status.TurnInput != 300 || status.TurnOutput != 80 {
		t.Fatalf("turn tokens = %d/%d, want newest request 300/80", status.TurnInput, status.TurnOutput)
	}
	if status.Usage == nil || status.Usage.Input != 350 || status.Usage.Output != 100 {
		t.Fatalf("session usage = %+v, want the sums 350/100 for the status bar", status.Usage)
	}
}
