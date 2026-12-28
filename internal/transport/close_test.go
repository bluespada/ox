package transport

import (
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldCloseSubscriptionsWhenHubCloses(t *testing.T) {
	hub := New()
	ch, cancel := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent, SessionID: "s1"})
	hub.Close()
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("subscription channel still open after Close")
		}
	case <-time.After(time.Second):
		t.Fatal("subscription channel not closed after Close")
	}
	cancel()
	if got := hub.Publish(&protocol.Envelope{Channel: protocol.ChannelAgent, Topic: "after"}); got != 0 {
		t.Fatalf("Publish() after Close = %d, want 0", got)
	}
	closed, cancel := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent})
	defer cancel()
	if _, ok := <-closed; ok {
		t.Fatal("Subscribe() after Close returned an open channel")
	}
	hub.Close()
}
