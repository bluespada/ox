package transport

import (
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldReplayRingWhenFromSeqIsAheadOfHub(t *testing.T) {
	hub := New()
	defer hub.Close()
	for _, text := range []string{"a", "b", "c"} {
		hub.Publish(&protocol.Envelope{Channel: protocol.ChannelAgent, Topic: protocol.TopicTextDelta, Payload: []byte(text)})
	}
	ch, cancel := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent, FromSeq: 99})
	defer cancel()
	for i, want := range []string{"a", "b", "c"} {
		select {
		case ev := <-ch:
			if string(ev.Payload) != want {
				t.Fatalf("event %d payload = %q, want %q", i, ev.Payload, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for replayed event %d", i)
		}
	}
}
