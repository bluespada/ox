package mcp

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
)

// TestShouldPushServerStateWhenAConnectFinishes guards the push half: the
// manager must hand the collector's published states to OnState, whole, so a
// client never has to poll for them.
func TestShouldPushServerStateWhenAConnectFinishes(t *testing.T) {
	session, cancel := fakeServer(t)
	defer cancel()
	var mu sync.Mutex
	var pushes [][]ServerState
	m := NewManager(Options{
		BatchQuiet: 5 * time.Millisecond,
		BatchMax:   20 * time.Millisecond,
		Connector: func(ctx context.Context, cfg *config.MCPServer, headers map[string]string, onTools func()) (TransportPair, error) {
			return TransportPair{Session: session}, nil
		},
		OnState: func(states []ServerState) {
			mu.Lock()
			pushes = append(pushes, append([]ServerState(nil), states...))
			mu.Unlock()
		},
	})
	m.Start(context.Background(), config.MCPResult{Servers: []config.MCPServer{{Name: "fake", Transport: config.TransportStdio, Command: "/bin/true", Enabled: true}}})
	defer m.Close()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(pushes)
		var last []ServerState
		if n > 0 {
			last = pushes[n-1]
		}
		mu.Unlock()
		if len(last) == 1 && last[0].Name == "fake" && last[0].Status == StatusConnected {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("pushes = %+v, want one connected state for fake", pushes)
}

// TestShouldPushOncePerBurstNotPerArrival keeps a connect burst from flooding
// the event channel: the batcher coalesces, and OnState fires once per flush.
func TestShouldPushOncePerBurstNotPerArrival(t *testing.T) {
	var mu sync.Mutex
	pushes := 0
	m := NewManager(Options{
		BatchQuiet: 20 * time.Millisecond,
		BatchMax:   60 * time.Millisecond,
		OnState: func([]ServerState) {
			mu.Lock()
			pushes++
			mu.Unlock()
		},
	})
	m.batch.onFlush = func(n int) {
		m.opts.OnState(m.States())
	}
	for i := 0; i < 5; i++ {
		m.batch.notify()
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := pushes
		mu.Unlock()
		if n > 0 {
			time.Sleep(80 * time.Millisecond)
			mu.Lock()
			got := pushes
			mu.Unlock()
			if got != 1 {
				t.Fatalf("pushes = %d, want 1 for a coalesced burst", got)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("OnState never fired")
}
