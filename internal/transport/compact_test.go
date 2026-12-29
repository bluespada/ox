package transport

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldCompactThroughActionsRPC(t *testing.T) {
	fake := &fakeActions{}
	dial := startActionsServer(t, fake)
	callCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	got, err := dial(callCtx).Compact(callCtx, "session-1", "focus on tests")

	if err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	if fake.sessionID != "session-1" || fake.compactInstructions != "focus on tests" {
		t.Fatalf("server saw session=%q instructions=%q, want session-1 focus on tests", fake.sessionID, fake.compactInstructions)
	}
	want := protocol.CompactionPayload{TokensBefore: 900, TokensAfter: 200, Summary: "summary", DropRows: 3}
	if got != want {
		t.Fatalf("Compact() = %+v, want %+v", got, want)
	}
}
