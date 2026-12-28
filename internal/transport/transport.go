// Package transport is the high-level pub/sub layer over the fixed channel
// protocol. One actor goroutine owns the hub state (sequence numbers, replay
// rings, subscribers), so there are no mutexes; callers talk to it through
// channels.
package transport

import (
	"sync"

	"github.com/bluespada/ox/internal/logger"
	"github.com/bluespada/ox/internal/protocol"
)

var hubLog = logger.NewScope("transport/hub")

// RingSize is how many recent events per channel Subscribe can replay.
const RingSize = 256

// SubscriberBuffer is the per-subscription queue length.
const SubscriberBuffer = 256

// Hub is the in-process pub/sub registry keyed by fixed channel.
type Hub struct {
	subscribe chan subscribeRequest
	publish   chan publishRequest
	seq       chan seqRequest
	count     chan countRequest
	cancel    chan cancelRequest
	stop      chan struct{}
	done      chan struct{}
	closeOnce sync.Once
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

type seqRequest struct {
	channel protocol.Channel
	reply   chan uint64
}

// countRequest counts the subscribers on one channel, optionally narrowed to
// one agent.
type countRequest struct {
	channel protocol.Channel
	agentID string
	reply   chan int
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
		seq:       make(chan seqRequest),
		count:     make(chan countRequest),
		cancel:    make(chan cancelRequest, 16),
		stop:      make(chan struct{}),
		done:      make(chan struct{}),
	}
	hubLog.Infof("init hub")
	go h.run()
	return h
}

// Close stops the owner goroutine and closes every live subscription channel.
// Publish after Close returns zero and Subscribe returns a closed channel.
func (h *Hub) Close() {
	h.closeOnce.Do(func() {
		hubLog.Infof("close hub")
		close(h.stop)
		<-h.done
	})
}

func (h *Hub) run() {
	defer close(h.done)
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
		case <-h.stop:
			for _, s := range channels {
				for id, sub := range s.subs {
					close(sub.ch)
					delete(s.subs, id)
				}
			}
			return
		case r := <-h.subscribe:
			s := state(r.req.Channel)
			sub := &subscriber{req: r.req, ch: make(chan protocol.Envelope, SubscriberBuffer)}
			id := s.next
			s.next++
			s.subs[id] = sub
			from := r.req.FromSeq
			if from > s.seq {
				// The sender started over and its sequence is behind ours;
				// replay what the ring still holds instead of nothing.
				from = 0
			}
			for i := range s.ring {
				ev := &s.ring[i]
				if ev.Seq <= from || !matches(r.req, ev) {
					continue
				}
				select {
				case sub.ch <- *ev:
				default:
				}
			}
			r.reply <- subscriptionReply{
				ch: sub.ch,
				cancel: func() {
					select {
					case h.cancel <- cancelRequest{channel: r.req.Channel, id: id}:
					case <-h.stop:
					}
				},
			}
		case r := <-h.seq:
			var current uint64
			if s := channels[r.channel]; s != nil {
				current = s.seq
			}
			r.reply <- current
		case r := <-h.count:
			n := 0
			if s := channels[r.channel]; s != nil {
				for _, sub := range s.subs {
					if r.agentID == "" || sub.req.AgentID == r.agentID {
						n++
					}
				}
			}
			r.reply <- n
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
				if !matches(sub.req, &r.ev) {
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
// After Close it returns a closed channel and a no-op cancel.
func (h *Hub) Subscribe(req protocol.SubscribeRequest) (events <-chan protocol.Envelope, cancel func()) {
	reply := make(chan subscriptionReply, 1)
	select {
	case h.subscribe <- subscribeRequest{req: req, reply: reply}:
	case <-h.stop:
		ch := make(chan protocol.Envelope)
		close(ch)
		return ch, func() {}
	}
	r := <-reply
	return r.ch, r.cancel
}

// Seq returns the channel's latest published sequence without assigning a new
// one. A closed hub returns zero.
func (h *Hub) Seq(channel protocol.Channel) uint64 {
	reply := make(chan uint64, 1)
	select {
	case h.seq <- seqRequest{channel: channel, reply: reply}:
	case <-h.stop:
		return 0
	}
	return <-reply
}

// Subscribers returns how many live subscriptions on channel carry agentID;
// an empty agentID counts every subscription on the channel. A closed hub
// returns zero.
func (h *Hub) Subscribers(channel protocol.Channel, agentID string) int {
	reply := make(chan int, 1)
	select {
	case h.count <- countRequest{channel: channel, agentID: agentID, reply: reply}:
	case <-h.stop:
		return 0
	}
	return <-reply
}

// Publish assigns the next sequence on the event's channel, records and fans
// out the event, and returns its sequence. A slow subscriber drops the event
// instead of blocking the publisher. Publish after Close returns zero.
func (h *Hub) Publish(ev *protocol.Envelope) uint64 {
	reply := make(chan uint64, 1)
	select {
	case h.publish <- publishRequest{ev: *ev, reply: reply}:
	case <-h.stop:
		return 0
	}
	return <-reply
}

func matches(req protocol.SubscribeRequest, ev *protocol.Envelope) bool {
	if req.AgentID != "" && ev.AgentID != req.AgentID {
		return false
	}
	if req.SessionID != "" && ev.SessionID != req.SessionID {
		return false
	}
	return true
}
