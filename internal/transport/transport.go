// Package transport is the high-level pub/sub layer over the fixed channel
// protocol. One actor goroutine owns the hub state (sequence numbers, replay
// rings, subscribers), so there are no mutexes; callers talk to it through
// channels.
package transport

import (
	"github.com/bluespada/ox/internal/protocol"
)

// RingSize is how many recent events per channel Subscribe can replay.
const RingSize = 256

// SubscriberBuffer is the per-subscription queue length.
const SubscriberBuffer = 256

// Hub is the in-process pub/sub registry keyed by fixed channel.
type Hub struct {
	subscribe chan subscribeRequest
	publish   chan publishRequest
	cancel    chan cancelRequest
}

type subscribeRequest struct {
	req   protocol.SubscribeRequest
	reply chan subscriptionReply
}

type subscriptionReply struct {
	ch     chan protocol.Envelope
	cancel func()
}

type publishRequest struct {
	ev    protocol.Envelope
	reply chan uint64
}

type cancelRequest struct {
	channel protocol.Channel
	id      int
}

type channelState struct {
	seq  uint64
	ring []protocol.Envelope
	subs map[int]*subscriber
	next int
}

type subscriber struct {
	req protocol.SubscribeRequest
	ch  chan protocol.Envelope
}

// New returns an empty hub and starts its owner goroutine.
func New() *Hub {
	h := &Hub{
		subscribe: make(chan subscribeRequest),
		publish:   make(chan publishRequest),
		cancel:    make(chan cancelRequest, 16),
	}
	go h.run()
	return h
}

func (h *Hub) run() {
	channels := map[protocol.Channel]*channelState{}
	state := func(ch protocol.Channel) *channelState {
		s, ok := channels[ch]
		if !ok {
			s = &channelState{subs: map[int]*subscriber{}}
			channels[ch] = s
		}
		return s
	}
	for {
		select {
		case r := <-h.subscribe:
			s := state(r.req.Channel)
			sub := &subscriber{req: r.req, ch: make(chan protocol.Envelope, SubscriberBuffer)}
			id := s.next
			s.next++
			s.subs[id] = sub
			for _, ev := range s.ring {
				if ev.Seq <= r.req.FromSeq || !matches(r.req, ev) {
					continue
				}
				select {
				case sub.ch <- ev:
				default:
				}
			}
			r.reply <- subscriptionReply{
				ch: sub.ch,
				cancel: func() {
					h.cancel <- cancelRequest{channel: r.req.Channel, id: id}
				},
			}
		case r := <-h.publish:
			s := state(r.ev.Channel)
			s.seq++
			r.ev.Seq = s.seq
			if len(s.ring) < RingSize {
				s.ring = append(s.ring, r.ev)
			} else {
				s.ring = append(s.ring[1:], r.ev)
			}
			for _, sub := range s.subs {
				if !matches(sub.req, r.ev) {
					continue
				}
				select {
				case sub.ch <- r.ev:
				default:
				}
			}
			r.reply <- r.ev.Seq
		case c := <-h.cancel:
			if s := channels[c.channel]; s != nil {
				delete(s.subs, c.id)
			}
		}
	}
}

// Subscribe registers a subscriber for req and returns its queue plus a cancel.
func (h *Hub) Subscribe(req protocol.SubscribeRequest) (<-chan protocol.Envelope, func()) {
	reply := make(chan subscriptionReply, 1)
	h.subscribe <- subscribeRequest{req: req, reply: reply}
	r := <-reply
	return r.ch, r.cancel
}

// Publish assigns the next sequence on the event's channel, records and fans
// out the event, and returns its sequence. A slow subscriber drops the event
// instead of blocking the publisher.
func (h *Hub) Publish(ev protocol.Envelope) uint64 {
	reply := make(chan uint64, 1)
	h.publish <- publishRequest{ev: ev, reply: reply}
	return <-reply
}

func matches(req protocol.SubscribeRequest, ev protocol.Envelope) bool {
	if req.AgentID != "" && ev.AgentID != req.AgentID {
		return false
	}
	if req.SessionID != "" && ev.SessionID != req.SessionID {
		return false
	}
	return true
}
