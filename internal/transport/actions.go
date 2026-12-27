package transport

import (
	"context"

	pb "github.com/bluespada/ox/internal/protobuf/v1"
	"github.com/bluespada/ox/internal/protocol"
)

// Actions is the server-side unary path for client requests that need an
// answer: submitting a prompt, acquiring an agent, replaying its stored
// transcript, listing skills, searching mention files, and reloading prompt
// snapshots. SubmitInput returns the sequence the server assigned to the
// accepted input. NewAgent creates a new agent or, when resume is set, attaches
// to an existing one. Reload returns how many agents were updated.
type Actions interface {
	SubmitInput(ctx context.Context, agentID, sessionID, text string) (uint64, error)
	NewAgent(ctx context.Context, parentID, sessionID string, resume, noSession bool) (protocol.AgentRef, error)
	Transcript(ctx context.Context, agentID string) ([]protocol.TranscriptItem, error)
	Skills(ctx context.Context, agentID string) ([]protocol.Skill, error)
	Mentions(ctx context.Context, agentID, query string, limit int) ([]protocol.MentionFile, error)
	Reload(ctx context.Context) (int, error)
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
		out = append(out, &pb.TranscriptItem{Kind: item.Kind, Name: item.Name, Text: item.Text, Args: item.Args})
	}
	return &pb.TranscriptResponse{Items: out}, nil
}

// Skills implements pb.ActionsService.
func (s *actionsService) Skills(ctx context.Context, req *pb.SkillsRequest) (*pb.SkillsResponse, error) {
	list, err := s.actions.Skills(ctx, req.GetAgentId())
	if err != nil {
		return nil, err
	}
	out := make([]*pb.Skill, 0, len(list))
	for _, skill := range list {
		out = append(out, &pb.Skill{Name: skill.Name, Description: skill.Description})
	}
	return &pb.SkillsResponse{Skills: out}, nil
}

// Mentions implements pb.ActionsService.
func (s *actionsService) Mentions(ctx context.Context, req *pb.MentionsRequest) (*pb.MentionsResponse, error) {
	files, err := s.actions.Mentions(ctx, req.GetAgentId(), req.GetQuery(), int(req.GetLimit()))
	if err != nil {
		return nil, err
	}
	out := make([]*pb.MentionFile, 0, len(files))
	for _, file := range files {
		out = append(out, &pb.MentionFile{Path: file.Path})
	}
	return &pb.MentionsResponse{Files: out}, nil
}

// Reload implements pb.ActionsService.
func (s *actionsService) Reload(ctx context.Context, _ *pb.ReloadRequest) (*pb.ReloadResponse, error) {
	agents, err := s.actions.Reload(ctx)
	if err != nil {
		return nil, err
	}
	return &pb.ReloadResponse{Agents: uint64(agents)}, nil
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
		items = append(items, protocol.TranscriptItem{Kind: item.GetKind(), Name: item.GetName(), Text: item.GetText(), Args: item.GetArgs()})
	}
	return items, nil
}

// Skills fetches the skills the agent's prompt snapshot can invoke, so the
// $skill completion source lists the same skills the model sees.
func (c *Client) Skills(ctx context.Context, agentID string) ([]protocol.Skill, error) {
	rpcLog.Infof("skills agent=%s", agentID)
	resp, err := c.actions.Skills(ctx, &pb.SkillsRequest{AgentId: agentID})
	if err != nil {
		rpcLog.Warnf("skills: %v", err)
		return nil, err
	}
	out := make([]protocol.Skill, 0, len(resp.GetSkills()))
	for _, skill := range resp.GetSkills() {
		out = append(out, protocol.Skill{Name: skill.GetName(), Description: skill.GetDescription()})
	}
	return out, nil
}

// Mentions searches the agent's workspace files for @mention completion. The
// server fuzzy-matches relative paths with butil and returns them ranked.
func (c *Client) Mentions(ctx context.Context, agentID, query string, limit int) ([]protocol.MentionFile, error) {
	rpcLog.Infof("mentions agent=%s query=%q limit=%d", agentID, query, limit)
	resp, err := c.actions.Mentions(ctx, &pb.MentionsRequest{AgentId: agentID, Query: query, Limit: int32(limit)})
	if err != nil {
		rpcLog.Warnf("mentions: %v", err)
		return nil, err
	}
	out := make([]protocol.MentionFile, 0, len(resp.GetFiles()))
	for _, file := range resp.GetFiles() {
		out = append(out, protocol.MentionFile{Path: file.GetPath()})
	}
	return out, nil
}

// Reload asks the server to rebuild every agent's prompt snapshot from disk.
func (c *Client) Reload(ctx context.Context) (int, error) {
	rpcLog.Infof("reload")
	resp, err := c.actions.Reload(ctx, &pb.ReloadRequest{})
	if err != nil {
		rpcLog.Warnf("reload: %v", err)
		return 0, err
	}
	return int(resp.GetAgents()), nil
}
