package state

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
)

// Seqs holds the per-channel resume points: the last event sequence seen on
// each channel so a reconnect resumes where the stream stopped.
type Seqs struct {
	Agent      uint64
	Compaction uint64
	Config     uint64
	Theme      uint64
	Sessions   uint64
	Actions    uint64
	Logs       uint64
}

// At returns the last sequence seen on channel.
func (s Seqs) At(channel protocol.Channel) uint64 {
	switch channel {
	case protocol.ChannelAgent:
		return s.Agent
	case protocol.ChannelCompaction:
		return s.Compaction
	case protocol.ChannelConfig:
		return s.Config
	case protocol.ChannelTheme:
		return s.Theme
	case protocol.ChannelSessions:
		return s.Sessions
	case protocol.ChannelActions:
		return s.Actions
	case protocol.ChannelLogs:
		return s.Logs
	default:
		return 0
	}
}

// Set moves channel to seq.
func (s *Seqs) Set(channel protocol.Channel, seq uint64) {
	switch channel {
	case protocol.ChannelAgent:
		s.Agent = seq
	case protocol.ChannelCompaction:
		s.Compaction = seq
	case protocol.ChannelConfig:
		s.Config = seq
	case protocol.ChannelTheme:
		s.Theme = seq
	case protocol.ChannelSessions:
		s.Sessions = seq
	case protocol.ChannelActions:
		s.Actions = seq
	case protocol.ChannelLogs:
		s.Logs = seq
	}
}

// ClientState is the live connection the screen talks to: the ttrpc client
// pointer, the agent and session this screen is bound to, and the resume
// sequences per channel. Components that need the connection read the client
// pointer straight from this store instead of going through the app shell.
type ClientState struct {
	Client  *transport.Client
	AgentID string
	Session string
	Seqs    Seqs
}

// NewClientState returns one screen's connection store. It is a screen store:
// created once per screen and handed to the pieces that read the connection,
// so two screens in one process (tests) never share a client pointer.
func NewClientState() *ranch.Store[ClientState] {
	return ranch.NewStore(ClientState{})
}
