package mcp

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
)

// TestShouldPushStateWhenListenerIsSetAfterStart is the regression for the
// Enable double-Enter: NewShared starts the first manager before the app wires
// the sink, so a listener captured at manager construction is nil forever and
// post-start transitions never push.
func TestShouldPushStateWhenListenerIsSetAfterStart(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"s": {"command": "/bin/true", "args": []}}`)
	s := newSharedForTest(t, dir)

	var mu sync.Mutex
	var got [][]ServerState
	s.SetStateListener(func(states []ServerState) {
		mu.Lock()
		got = append(got, append([]ServerState(nil), states...))
		mu.Unlock()
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n > 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("pushes = %+v, want one snapshot after the listener was set", got)
}

// A manager built before the listener is set must still push on the next
// transition, not only the ones the setter replays.
func TestShouldPushLaterTransitionOnAPreExistingManager(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeSharedConfig(t, dir, `{"s": {"command": "/bin/true", "args": [], "enabled": false}}`)
	s := newSharedForTest(t, dir)
	mgr := s.mgr.Load()
	if mgr == nil {
		t.Fatal("no manager for a disabled-only config")
	}

	var mu sync.Mutex
	var got [][]ServerState
	s.SetStateListener(func(states []ServerState) {
		mu.Lock()
		got = append(got, append([]ServerState(nil), states...))
		mu.Unlock()
	})

	mgr.SetEnabled("s", true)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		for _, snap := range got {
			for _, st := range snap {
				// The point is that a later transition reaches a listener that
				// was set after the manager existed. /bin/true is not a real MCP
				// server, so any post-set status counts. The initial disabled
				// snapshot is replayed by the setter itself.
				if st.Name == "s" && st.Status == StatusConnecting {
					mu.Unlock()
					return
				}
			}
		}
		mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("pushes = %+v, want a connected state for s after enable", got)
}

var _ = context.Background
var _ = config.DefaultMCPTimeoutMs
