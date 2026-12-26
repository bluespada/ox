package transport

import (
	"context"

	pb "github.com/bluespada/ox/internal/protobuf/v1"
	"github.com/bluespada/ox/internal/protocol"
)

// Actions is the server-side unary path for client requests that need an
// answer: submitting a prompt, acquiring an agent, and replaying its stored
// transcript. SubmitInput returns the sequence the server assigned to the
// accepted input. NewAgent creates a new agent or, when resume is set,
// attaches to an existing one.
type Actions interface {
	SubmitInput(ctx context.Context, agentID, sessionID, text string) (uint64, error)
	NewAgent(ctx context.Context, parentID, sessionID string, resume, noSession bool) (protocol.AgentRef, error)
	Transcript(ctx context.Context, agentID string) ([]protocol.TranscriptItem, error)
}

type actionsService struct {
	actions Actions
}

// SubmitInput implements pb.ActionsService.
func (s *actionsService) SubmitInput(ctx context.Context, req *pb.InputRequest) (*pb.InputResponse, error) {
	seq, err := s.actions.SubmitInput(ctx, req.GetAgentId(), req.GetSessionId(), req.GetText())
	if err != nil {
		return nil, err
	}
	return &pb.InputResponse{Seq: seq}, nil
}

// NewAgent implements pb.ActionsService.
func (s *actionsService) NewAgent(ctx context.Context, req *pb.NewAgentRequest) (*pb.NewAgentResponse, error) {
	ref, err := s.actions.NewAgent(ctx, req.GetParentId(), req.GetSessionId(), req.GetResume(), req.GetNoSession())
	if err != nil {
		return nil, err
	}
	return &pb.NewAgentResponse{AgentId: ref.ID, SessionId: ref.SessionID, Seq: ref.Seq}, nil
}

// Transcript implements pb.ActionsService.
func (s *actionsService) Transcript(ctx context.Context, req *pb.TranscriptRequest) (*pb.TranscriptResponse, error) {
	items, err := s.actions.Transcript(ctx, req.GetAgentId())
	if err != nil {
		return nil, err
	}
	out := make([]*pb.TranscriptItem, 0, len(items))
	for _, item := range items {
		out = append(out, &pb.TranscriptItem{Kind: item.Kind, Name: item.Name, Text: item.Text})
	}
	return &pb.TranscriptResponse{Items: out}, nil
}

// RegisterActions attaches the unary Actions service to the server's ttrpc
// endpoint. It must be called before Serve.
func (s *Server) RegisterActions(actions Actions) {
	pb.RegisterActionsService(s.srv.TTRPC(), &actionsService{actions: actions})
}

// SubmitInput sends one prompt to the server and waits for its accepted
// sequence. An error means the server did not accept the input.
func (c *Client) SubmitInput(ctx context.Context, agentID, sessionID, text string) (uint64, error) {
	rpcLog.Infof("submit input agent=%s chars=%d", agentID, len(text))
	resp, err := c.actions.SubmitInput(ctx, &pb.InputRequest{AgentId: agentID, SessionId: sessionID, Text: text})
	if err != nil {
		rpcLog.Warnf("submit input: %v", err)
		return 0, err
	}
	return resp.GetSeq(), nil
}

// NewAgent asks the server for an agent. A fresh agent is created unless
// resume is set, in which case an existing agent is reused when one is in the
// pool.
func (c *Client) NewAgent(ctx context.Context, parentID, sessionID string, resume, noSession bool) (protocol.AgentRef, error) {
	rpcLog.Infof("new agent parent=%s session=%s resume=%t no_session=%t", parentID, sessionID, resume, noSession)
	resp, err := c.actions.NewAgent(ctx, &pb.NewAgentRequest{ParentId: parentID, SessionId: sessionID, Resume: resume, NoSession: noSession})
	if err != nil {
		rpcLog.Warnf("new agent: %v", err)
		return protocol.AgentRef{}, err
	}
	return protocol.AgentRef{ID: resp.GetAgentId(), SessionID: resp.GetSessionId(), Seq: resp.GetSeq()}, nil
}

// Transcript fetches the stored transcript rows of the agent so an attaching
// client can replay the earlier turns before it subscribes to new events.
func (c *Client) Transcript(ctx context.Context, agentID string) ([]protocol.TranscriptItem, error) {
	rpcLog.Infof("transcript agent=%s", agentID)
	resp, err := c.actions.Transcript(ctx, &pb.TranscriptRequest{AgentId: agentID})
	if err != nil {
		rpcLog.Warnf("transcript: %v", err)
		return nil, err
	}
	items := make([]protocol.TranscriptItem, 0, len(resp.GetItems()))
	for _, item := range resp.GetItems() {
		items = append(items, protocol.TranscriptItem{Kind: item.GetKind(), Name: item.GetName(), Text: item.GetText()})
	}
	return items, nil
}
