package transport

import (
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldCountSubscribersPerSession(t *testing.T) {
	hub := New()
	defer hub.Close()
	_, cancelA := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent, SessionID: "session-1"})
	defer cancelA()
	_, cancelB := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent, SessionID: "session-1"})
	defer cancelB()
	_, cancelOther := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent, SessionID: "session-2"})
	defer cancelOther()
	_, cancelLogs := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelLogs})
	defer cancelLogs()

	if got := hub.Subscribers(protocol.ChannelAgent, "session-1"); got != 2 {
		t.Fatalf("session-1 subscribers = %d, want 2", got)
	}
	if got := hub.Subscribers(protocol.ChannelAgent, "session-2"); got != 1 {
		t.Fatalf("session-2 subscribers = %d, want 1", got)
	}
	if got := hub.Subscribers(protocol.ChannelAgent, ""); got != 3 {
		t.Fatalf("channel subscribers = %d, want 3", got)
	}
	if got := hub.Subscribers(protocol.ChannelLogs, "session-1"); got != 0 {
		t.Fatalf("logs channel session-1 subscribers = %d, want 0", got)
	}

	cancelA()
	deadline := time.Now().Add(time.Second)
	for hub.Subscribers(protocol.ChannelAgent, "session-1") != 1 {
		if time.Now().After(deadline) {
			t.Fatal("cancel did not drop session-1 subscriber")
		}
		time.Sleep(time.Millisecond)
	}
}
