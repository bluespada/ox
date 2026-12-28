// Package protocol is the Go contract carried over ttrpc: fixed channels,
// event topics, the event envelope, and typed payload helpers. Payload bytes
// are JSON and may be nil for actions that need no data.
package protocol

import (
	"encoding/json"

	pb "github.com/bluespada/ox/internal/protobuf/v1"
)

// Channel is one fixed subscription channel.
type Channel string

const (
	ChannelAgent      Channel = "agent"
	ChannelCompaction Channel = "compaction"
	ChannelConfig     Channel = "config"
	ChannelTheme      Channel = "theme"
	ChannelSessions   Channel = "sessions"
	ChannelActions    Channel = "actions"
	ChannelLogs       Channel = "logs"
)

// SubscribeRequest asks a server for one channel, scoped to a session when
// set, resuming after FromSeq. The session ID is the only identity: the live
// agent running that session is addressed by it.
type SubscribeRequest struct {
	Channel   Channel
	SessionID string
	FromSeq   uint64
}

// Envelope is one published message. SessionID names the session the event
// belongs to. Seq is assigned by the hub; Revision orders state-like channels
// such as config and theme. Payload may be nil for topics that carry no data,
// such as session_new and agent_close.
type Envelope struct {
	Channel   Channel
	SessionID string
	Seq       uint64
	Revision  uint64
	Topic     Topic
	Payload   json.RawMessage
}

// Marshal sets the event payload from a value. A nil value leaves the payload
// empty.
func (e *Envelope) Marshal(v any) Envelope {
	if v == nil {
		e.Payload = nil
		return *e
	}
	data, err := json.Marshal(v)
	if err != nil {
		return *e
	}
	e.Payload = data
	return *e
}

// Decode unmarshals the payload into v. An empty payload leaves v untouched.
func (e *Envelope) Decode(v any) error {
	if len(e.Payload) == 0 {
		return nil
	}
	return json.Unmarshal(e.Payload, v)
}

// Proto converts the request to its wire message.
func (r SubscribeRequest) Proto() *pb.SubscribeRequest {
	return &pb.SubscribeRequest{
		Channel:   string(r.Channel),
		SessionId: r.SessionID,
		FromSeq:   r.FromSeq,
	}
}

// SubscribeFromProto converts a wire request to the Go request.
func SubscribeFromProto(p *pb.SubscribeRequest) SubscribeRequest {
	if p == nil {
		return SubscribeRequest{}
	}
	return SubscribeRequest{
		Channel:   Channel(p.Channel),
		SessionID: p.SessionId,
		FromSeq:   p.FromSeq,
	}
}

// Proto converts the event to its wire message.
func (e *Envelope) Proto() *pb.Event {
	return &pb.Event{
		Channel:   string(e.Channel),
		SessionId: e.SessionID,
		Seq:       e.Seq,
		Revision:  e.Revision,
		Topic:     string(e.Topic),
		Payload:   append([]byte(nil), e.Payload...),
	}
}

// EnvelopeFromProto converts a wire event to the Go event.
func EnvelopeFromProto(p *pb.Event) Envelope {
	if p == nil {
		return Envelope{}
	}
	var payload json.RawMessage
	if len(p.Payload) > 0 {
		payload = append(json.RawMessage(nil), p.Payload...)
	}
	return Envelope{
		Channel:   Channel(p.Channel),
		SessionID: p.SessionId,
		Seq:       p.Seq,
		Revision:  p.Revision,
		Topic:     Topic(p.Topic),
		Payload:   payload,
	}
}
