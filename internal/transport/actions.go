package transport

import (
	"context"
	"errors"

	pb "github.com/bluespada/ox/internal/protobuf/v1"
	"github.com/bluespada/ox/internal/protocol"
)

// Actions is the server-side unary path for client requests that need an
// answer: submitting a prompt, acquiring the agent for a session, replaying
// its stored transcript, listing skills, searching mention files, reloading
// prompt snapshots, selecting the session's model and effort, and listing the
// configured models. Every call addresses the session by its session ID; there
// is no separate agent ID. SubmitInput returns the sequence the server assigned
// to the accepted input. NewAgent acquires the agent for a fresh or, when
// resume is set, an existing session. Reload returns how many agents were
// updated. SetModel sets the session's model ref and effort level and returns
// the resolved pair. Models lists every configured model, or only the named
// model with its supported effort levels. Cancel stops the session's running
// turn. DrainQueue removes the queued prompts behind the running turn and
// returns them joined.
type mcpTokenActions interface {
	MCPActionToken(ctx context.Context, sessionID, server, action, tool, token string, enabled bool) error
	MCPAdd(ctx context.Context, sessionID string, spec protocol.MCPAddSpec) error
}

type Actions interface {
	SubmitInput(ctx context.Context, sessionID, text string) (uint64, error)
	NewAgent(ctx context.Context, parentSessionID, sessionID, cwd string, resume, noSession bool) (protocol.AgentRef, error)
	Transcript(ctx context.Context, sessionID string) (protocol.TranscriptView, error)
	Skills(ctx context.Context, sessionID string) ([]protocol.Skill, error)
	Mentions(ctx context.Context, sessionID, query string, limit int) ([]protocol.MentionFile, error)
	Reload(ctx context.Context) (int, error)
	SetModel(ctx context.Context, sessionID, model, effort string) (protocol.ModelPayload, error)
	Models(ctx context.Context, sessionID, model string) ([]protocol.ModelInfo, error)
	Cancel(ctx context.Context, sessionID string) error
	Spawn(ctx context.Context, parentSessionID string, ephemeral bool, system string) (protocol.AgentRef, error)
	CloseAgent(ctx context.Context, sessionID string) error
	Compact(ctx context.Context, sessionID, instructions string) (protocol.CompactionPayload, error)
	DrainQueue(ctx context.Context, sessionID string) (string, error)
	Sessions(ctx context.Context, sessionID string) ([]protocol.SessionSummary, error)
	MCP(ctx context.Context, sessionID string) ([]protocol.MCPServerSummary, error)
	MCPAction(ctx context.Context, sessionID, server, action, tool string, enabled bool) error
}

type actionsService struct {
	actions Actions
}

// SubmitInput implements pb.ActionsService.
func (s *actionsService) SubmitInput(ctx context.Context, req *pb.InputRequest) (*pb.InputResponse, error) {
	seq, err := s.actions.SubmitInput(ctx, req.GetSessionId(), req.GetText())
	if err != nil {
		return nil, err
	}
	return &pb.InputResponse{Seq: seq}, nil
}

// NewAgent implements pb.ActionsService.
func (s *actionsService) NewAgent(ctx context.Context, req *pb.NewAgentRequest) (*pb.NewAgentResponse, error) {
	ref, err := s.actions.NewAgent(ctx, req.GetParentSessionId(), req.GetSessionId(), req.GetCwd(), req.GetResume(), req.GetNoSession())
	if err != nil {
		return nil, err
	}
	return &pb.NewAgentResponse{SessionId: ref.SessionID, Seq: ref.Seq, Model: ref.Model, Effort: ref.Effort}, nil
}

// Transcript implements pb.ActionsService.
func (s *actionsService) Transcript(ctx context.Context, req *pb.TranscriptRequest) (*pb.TranscriptResponse, error) {
	view, err := s.actions.Transcript(ctx, req.GetSessionId())
	if err != nil {
		return nil, err
	}
	out := make([]*pb.TranscriptItem, 0, len(view.Items))
	for _, item := range view.Items {
		out = append(out, &pb.TranscriptItem{
			Kind:         item.Kind,
			Level:        item.Level,
			Name:         item.Name,
			Text:         item.Text,
			Args:         item.Args,
			TokensBefore: item.TokensBefore,
			TokensAfter:  item.TokensAfter,
			ThinkingMs:   item.ThinkingMs,
			ToolMs:       item.ToolMs,
			TurnMs:       item.TurnMs,
		})
	}
	resp := &pb.TranscriptResponse{Items: out, Queue: view.Queue}
	if view.Turn != nil {
		resp.Turn = &pb.TurnStatus{
			Status:    view.Turn.Status,
			Input:     int64(view.Turn.Input),
			Output:    int64(view.Turn.Output),
			StartedMs: view.Turn.StartedMs,
		}
	}
	if view.Compaction != nil {
		resp.Compaction = &pb.CompactionStatus{
			Reason:    view.Compaction.Reason,
			StartedMs: view.Compaction.StartedMs,
		}
	}
	resp.Usage = usageStateToProto(view.Usage)
	return resp, nil
}

// Skills implements pb.ActionsService.
func (s *actionsService) Skills(ctx context.Context, req *pb.SkillsRequest) (*pb.SkillsResponse, error) {
	list, err := s.actions.Skills(ctx, req.GetSessionId())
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
	files, err := s.actions.Mentions(ctx, req.GetSessionId(), req.GetQuery(), int(req.GetLimit()))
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

// SetModel implements pb.ActionsService.
func (s *actionsService) SetModel(ctx context.Context, req *pb.SetModelRequest) (*pb.SetModelResponse, error) {
	selection, err := s.actions.SetModel(ctx, req.GetSessionId(), req.GetModel(), req.GetEffort())
	if err != nil {
		return nil, err
	}
	return &pb.SetModelResponse{Model: selection.Model, Effort: selection.Effort}, nil
}

// Models implements pb.ActionsService.
func (s *actionsService) Models(ctx context.Context, req *pb.ModelsRequest) (*pb.ModelsResponse, error) {
	list, err := s.actions.Models(ctx, req.GetSessionId(), req.GetModel())
	if err != nil {
		return nil, err
	}
	out := make([]*pb.ModelInfo, 0, len(list))
	for _, info := range list {
		out = append(out, &pb.ModelInfo{Ref: info.Ref, Name: info.Name, Efforts: info.Efforts, MaxContext: int64(info.MaxContext)})
	}
	return &pb.ModelsResponse{Models: out}, nil
}

// Cancel implements pb.ActionsService.
func (s *actionsService) Cancel(ctx context.Context, req *pb.CancelRequest) (*pb.CancelResponse, error) {
	if err := s.actions.Cancel(ctx, req.GetSessionId()); err != nil {
		return nil, err
	}
	return &pb.CancelResponse{}, nil
}

// Spawn implements pb.ActionsService.
func (s *actionsService) Spawn(ctx context.Context, req *pb.SpawnRequest) (*pb.NewAgentResponse, error) {
	ref, err := s.actions.Spawn(ctx, req.GetParentSessionId(), req.GetEphemeral(), req.GetSystem())
	if err != nil {
		return nil, err
	}
	return &pb.NewAgentResponse{SessionId: ref.SessionID, Seq: ref.Seq, Model: ref.Model, Effort: ref.Effort}, nil
}

// Close implements pb.ActionsService.
func (s *actionsService) Close(ctx context.Context, req *pb.CloseRequest) (*pb.CloseResponse, error) {
	if err := s.actions.CloseAgent(ctx, req.GetSessionId()); err != nil {
		return nil, err
	}
	return &pb.CloseResponse{}, nil
}

// Compact implements pb.ActionsService.
func (s *actionsService) Compact(ctx context.Context, req *pb.CompactRequest) (*pb.CompactResponse, error) {
	result, err := s.actions.Compact(ctx, req.GetSessionId(), req.GetInstructions())
	if err != nil {
		return nil, err
	}
	return &pb.CompactResponse{
		TokensBefore: int64(result.TokensBefore),
		TokensAfter:  int64(result.TokensAfter),
		Summary:      result.Summary,
		DropRows:     int64(result.DropRows),
	}, nil
}

// DrainQueue implements pb.ActionsService.
func (s *actionsService) DrainQueue(ctx context.Context, req *pb.DrainQueueRequest) (*pb.DrainQueueResponse, error) {
	text, err := s.actions.DrainQueue(ctx, req.GetSessionId())
	if err != nil {
		return nil, err
	}
	return &pb.DrainQueueResponse{Text: text}, nil
}

// Sessions implements pb.ActionsService.
func (s *actionsService) Sessions(ctx context.Context, req *pb.SessionsRequest) (*pb.SessionsResponse, error) {
	list, err := s.actions.Sessions(ctx, req.GetSessionId())
	if err != nil {
		return nil, err
	}
	out := make([]*pb.SessionSummary, 0, len(list))
	for _, summary := range list {
		out = append(out, &pb.SessionSummary{
			Id:      summary.ID,
			Cwd:     summary.CWD,
			Title:   summary.Title,
			Preview: summary.Preview,
			Age:     summary.Age,
			Entries: int32(summary.Entries),
			Turns:   int32(summary.Turns),
			Model:   summary.Model,
			Effort:  summary.Effort,
		})
	}
	return &pb.SessionsResponse{Sessions: out}, nil
}

// MCP implements pb.ActionsService.
func (s *actionsService) MCP(ctx context.Context, req *pb.MCPRequest) (*pb.MCPResponse, error) {
	list, err := s.actions.MCP(ctx, req.GetSessionId())
	if err != nil {
		return nil, err
	}
	out := make([]*pb.MCPServerSummary, 0, len(list))
	for i := range list {
		srv := &list[i]
		out = append(out, &pb.MCPServerSummary{
			Name:          srv.Name,
			Status:        srv.Status,
			ToolCount:     int32(srv.ToolCount),
			Error:         srv.Error,
			Target:        srv.Target,
			File:          srv.File,
			Protocol:      srv.Protocol,
			HasResources:  srv.HasResources,
			AuthMethod:    srv.AuthMethod,
			SignedIn:      srv.SignedIn,
			AuthSource:    srv.AuthSource,
			AuthScope:     srv.AuthScope,
			Transport:     srv.Transport,
			Scope:         srv.Scope,
			Description:   srv.Description,
			Enabled:       srv.Enabled,
			DeferredAll:   srv.DeferredAll,
			Tools:         pbTools(srv.Tools),
			DeferredTools: srv.DeferredTools,
			AuthUrl:       srv.AuthURL,
		})
	}
	return &pb.MCPResponse{Servers: out}, nil
}

func pbTools(in []protocol.MCPToolSummary) []*pb.MCPToolSummary {
	if len(in) == 0 {
		return nil
	}
	out := make([]*pb.MCPToolSummary, len(in))
	for i, tool := range in {
		out[i] = &pb.MCPToolSummary{Name: tool.Name, Description: tool.Description, Deferred: tool.Deferred}
	}
	return out
}

func protocolTools(in []*pb.MCPToolSummary) []protocol.MCPToolSummary {
	if len(in) == 0 {
		return nil
	}
	out := make([]protocol.MCPToolSummary, len(in))
	for i, tool := range in {
		out[i] = protocol.MCPToolSummary{Name: tool.GetName(), Description: tool.GetDescription(), Deferred: tool.GetDeferred()}
	}
	return out
}

// MCPAction implements pb.ActionsService.
func (s *actionsService) MCPAction(ctx context.Context, req *pb.MCPActionRequest) (*pb.MCPActionResponse, error) {
	var err error
	if ta, ok := s.actions.(mcpTokenActions); ok {
		err = ta.MCPActionToken(ctx, req.GetSessionId(), req.GetServer(), req.GetAction(), req.GetTool(), req.GetToken(), req.GetEnabled())
	} else {
		err = s.actions.MCPAction(ctx, req.GetSessionId(), req.GetServer(), req.GetAction(), req.GetTool(), req.GetEnabled())
	}
	if err != nil {
		return nil, err
	}
	return &pb.MCPActionResponse{Ok: true}, nil
}

func (s *actionsService) MCPAdd(ctx context.Context, req *pb.MCPAddRequest) (*pb.MCPAddResponse, error) {
	ta, ok := s.actions.(mcpTokenActions)
	if !ok {
		return nil, errors.New("mcp add not supported")
	}
	spec := protocol.MCPAddSpec{Name: req.GetName(), URL: req.GetUrl(), Command: req.GetCommand(), Args: req.GetArgs(), Env: req.GetEnv(), Headers: req.GetHeaders(), Cwd: req.GetCwd(), Description: req.GetDescription(), DeferredAll: req.GetDeferredAll(), HasDeferred: req.GetHasDeferred(), DeferredTools: req.GetDeferredTools(), Enabled: req.GetEnabled(), Scope: req.GetScope()}
	if err := ta.MCPAdd(ctx, req.GetSessionId(), spec); err != nil {
		return nil, err
	}
	return &pb.MCPAddResponse{Ok: true}, nil
}

// RegisterActions attaches the unary Actions service to the server's ttrpc
// endpoint. It must be called before Serve.
func (s *Server) RegisterActions(actions Actions) {
	pb.RegisterActionsService(s.srv.TTRPC(), &actionsService{actions: actions})
}

// SubmitInput sends one prompt to the server for session sessionID and waits
// for its accepted sequence. An error means the server did not accept the
// input.
func (c *Client) SubmitInput(ctx context.Context, sessionID, text string) (uint64, error) {
	rpcLog.Infof("submit input session=%s chars=%d", sessionID, len(text))
	resp, err := c.actions.SubmitInput(ctx, &pb.InputRequest{SessionId: sessionID, Text: text})
	if err != nil {
		rpcLog.Warnf("submit input: %v", err)
		return 0, err
	}
	return resp.GetSeq(), nil
}

// NewAgent asks the server for the agent of a session. A fresh session is
// created unless resume is set, in which case an existing session is resolved
// and its live agent is reused when one is in the pool.
func (c *Client) NewAgent(ctx context.Context, parentSessionID, sessionID, cwd string, resume, noSession bool) (protocol.AgentRef, error) {
	rpcLog.Infof("new agent parent=%s session=%s resume=%t no_session=%t", parentSessionID, sessionID, resume, noSession)
	resp, err := c.actions.NewAgent(ctx, &pb.NewAgentRequest{
		ParentSessionId: parentSessionID,
		SessionId:       sessionID,
		Resume:          resume,
		NoSession:       noSession,
		Cwd:             cwd,
	})
	if err != nil {
		rpcLog.Warnf("new agent: %v", err)
		return protocol.AgentRef{}, err
	}
	return protocol.AgentRef{
		SessionID: resp.GetSessionId(),
		Seq:       resp.GetSeq(),
		Model:     resp.GetModel(),
		Effort:    resp.GetEffort(),
	}, nil
}

// Transcript fetches the stored transcript rows of the session and the status
// of a turn still running, so an attaching client can replay earlier turns and
// restore the indicator before it subscribes to new events.
func (c *Client) Transcript(ctx context.Context, sessionID string) (protocol.TranscriptView, error) {
	rpcLog.Infof("transcript session=%s", sessionID)
	resp, err := c.actions.Transcript(ctx, &pb.TranscriptRequest{SessionId: sessionID})
	if err != nil {
		rpcLog.Warnf("transcript: %v", err)
		return protocol.TranscriptView{}, err
	}
	items := make([]protocol.TranscriptItem, 0, len(resp.GetItems()))
	for _, item := range resp.GetItems() {
		items = append(items, protocol.TranscriptItem{
			Kind:         item.GetKind(),
			Level:        item.GetLevel(),
			Name:         item.GetName(),
			Text:         item.GetText(),
			Args:         item.GetArgs(),
			TokensBefore: item.GetTokensBefore(),
			TokensAfter:  item.GetTokensAfter(),
			ThinkingMs:   item.GetThinkingMs(),
			ToolMs:       item.GetToolMs(),
			TurnMs:       item.GetTurnMs(),
		})
	}
	view := protocol.TranscriptView{Items: items, Queue: resp.GetQueue(), Usage: usageStateFromProto(resp.GetUsage())}
	if turn := resp.GetTurn(); turn != nil {
		view.Turn = &protocol.TurnStatus{
			Status:    turn.GetStatus(),
			Input:     int(turn.GetInput()),
			Output:    int(turn.GetOutput()),
			StartedMs: turn.GetStartedMs(),
		}
	}
	if compaction := resp.GetCompaction(); compaction != nil {
		view.Compaction = &protocol.CompactionStatus{
			Reason:    compaction.GetReason(),
			StartedMs: compaction.GetStartedMs(),
		}
	}
	return view, nil
}

// Skills fetches the skills the session's prompt snapshot can invoke, so the
// $skill completion source lists the same skills the model sees.
func (c *Client) Skills(ctx context.Context, sessionID string) ([]protocol.Skill, error) {
	rpcLog.Infof("skills session=%s", sessionID)
	resp, err := c.actions.Skills(ctx, &pb.SkillsRequest{SessionId: sessionID})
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

// Mentions searches the session's workspace files for @mention completion. The
// server fuzzy-matches relative paths with butil and returns them ranked.
func (c *Client) Mentions(ctx context.Context, sessionID, query string, limit int) ([]protocol.MentionFile, error) {
	rpcLog.Infof("mentions session=%s query=%q limit=%d", sessionID, query, limit)
	resp, err := c.actions.Mentions(ctx, &pb.MentionsRequest{SessionId: sessionID, Query: query, Limit: int32(limit)})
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

// SetModel sets the session's model ref and effort level on the server and
// returns the resolved selection.
func (c *Client) SetModel(ctx context.Context, sessionID, model, effort string) (protocol.ModelPayload, error) {
	rpcLog.Infof("set model session=%s model=%s effort=%s", sessionID, model, effort)
	resp, err := c.actions.SetModel(ctx, &pb.SetModelRequest{SessionId: sessionID, Model: model, Effort: effort})
	if err != nil {
		rpcLog.Warnf("set model: %v", err)
		return protocol.ModelPayload{}, err
	}
	return protocol.ModelPayload{Model: resp.GetModel(), Effort: resp.GetEffort()}, nil
}

// Models lists the configured models and their effort levels for sessionID.
// A non-empty model narrows the answer to that one model, so the client can
// filter effort completion without reading configuration itself.
func (c *Client) Models(ctx context.Context, sessionID, model string) ([]protocol.ModelInfo, error) {
	rpcLog.Infof("models session=%s model=%s", sessionID, model)
	resp, err := c.actions.Models(ctx, &pb.ModelsRequest{SessionId: sessionID, Model: model})
	if err != nil {
		rpcLog.Warnf("models: %v", err)
		return nil, err
	}
	out := make([]protocol.ModelInfo, 0, len(resp.GetModels()))
	for _, info := range resp.GetModels() {
		out = append(out, protocol.ModelInfo{
			Ref:        info.GetRef(),
			Name:       info.GetName(),
			Efforts:    append([]string(nil), info.GetEfforts()...),
			MaxContext: int(info.GetMaxContext()),
		})
	}
	return out, nil
}

// Spawn asks the server for a child agent under parentSessionID. An ephemeral
// child keeps its session in memory and writes nothing to disk. The child's
// events arrive on the agent channel scoped to the returned session ID.
func (c *Client) Spawn(ctx context.Context, parentSessionID string, ephemeral bool, system string) (protocol.AgentRef, error) {
	rpcLog.Infof("spawn agent parent=%s ephemeral=%t", parentSessionID, ephemeral)
	resp, err := c.actions.Spawn(ctx, &pb.SpawnRequest{ParentSessionId: parentSessionID, Ephemeral: ephemeral, System: system})
	if err != nil {
		rpcLog.Warnf("spawn agent: %v", err)
		return protocol.AgentRef{}, err
	}
	return protocol.AgentRef{
		SessionID: resp.GetSessionId(),
		Seq:       resp.GetSeq(),
		Model:     resp.GetModel(),
		Effort:    resp.GetEffort(),
	}, nil
}

// CloseAgent asks the server to release the agent of sessionID and close its
// session store. The session file on disk, when one exists, stays.
func (c *Client) CloseAgent(ctx context.Context, sessionID string) error {
	rpcLog.Infof("close agent session=%s", sessionID)
	if _, err := c.actions.Close(ctx, &pb.CloseRequest{SessionId: sessionID}); err != nil {
		rpcLog.Warnf("close agent: %v", err)
		return err
	}
	return nil
}

// Compact asks the server to compact the session's context with the optional
// focus instructions. The compaction lifecycle events arrive on the agent
// channel of the session as it runs; the reply carries the result.
func (c *Client) Compact(ctx context.Context, sessionID, instructions string) (protocol.CompactionPayload, error) {
	rpcLog.Infof("compact session=%s", sessionID)
	resp, err := c.actions.Compact(ctx, &pb.CompactRequest{SessionId: sessionID, Instructions: instructions})
	if err != nil {
		rpcLog.Warnf("compact: %v", err)
		return protocol.CompactionPayload{}, err
	}
	return protocol.CompactionPayload{
		TokensBefore: int(resp.GetTokensBefore()),
		TokensAfter:  int(resp.GetTokensAfter()),
		Summary:      resp.GetSummary(),
		DropRows:     int(resp.GetDropRows()),
	}, nil
}

// Sessions lists every stored session for the resume picker, newest first.
// The picker caches the list and filters by workspace and query on the
// client, so one request serves both scope tabs.
func (c *Client) Sessions(ctx context.Context, sessionID string) ([]protocol.SessionSummary, error) {
	rpcLog.Infof("sessions session=%s", sessionID)
	resp, err := c.actions.Sessions(ctx, &pb.SessionsRequest{SessionId: sessionID})
	if err != nil {
		rpcLog.Warnf("sessions: %v", err)
		return nil, err
	}
	out := make([]protocol.SessionSummary, 0, len(resp.GetSessions()))
	for _, summary := range resp.GetSessions() {
		out = append(out, protocol.SessionSummary{
			ID:      summary.GetId(),
			CWD:     summary.GetCwd(),
			Title:   summary.GetTitle(),
			Preview: summary.GetPreview(),
			Age:     summary.GetAge(),
			Entries: int(summary.GetEntries()),
			Turns:   int(summary.GetTurns()),
			Model:   summary.GetModel(),
			Effort:  summary.GetEffort(),
		})
	}
	return out, nil
}

// MCP lists the daemon's MCP servers for the manager screen.
func (c *Client) MCP(ctx context.Context, sessionID string) ([]protocol.MCPServerSummary, error) {
	rpcLog.Infof("mcp session=%s", sessionID)
	resp, err := c.actions.MCP(ctx, &pb.MCPRequest{SessionId: sessionID})
	if err != nil {
		rpcLog.Warnf("mcp: %v", err)
		return nil, err
	}
	out := make([]protocol.MCPServerSummary, 0, len(resp.GetServers()))
	for _, srv := range resp.GetServers() {
		out = append(out, protocol.MCPServerSummary{
			Name:          srv.GetName(),
			Status:        srv.GetStatus(),
			ToolCount:     int(srv.GetToolCount()),
			Error:         srv.GetError(),
			Target:        srv.GetTarget(),
			File:          srv.GetFile(),
			Protocol:      srv.GetProtocol(),
			HasResources:  srv.GetHasResources(),
			AuthMethod:    srv.GetAuthMethod(),
			SignedIn:      srv.GetSignedIn(),
			AuthSource:    srv.GetAuthSource(),
			AuthScope:     srv.GetAuthScope(),
			Transport:     srv.GetTransport(),
			Scope:         srv.GetScope(),
			Description:   srv.GetDescription(),
			Enabled:       srv.GetEnabled(),
			DeferredAll:   srv.GetDeferredAll(),
			Tools:         protocolTools(srv.GetTools()),
			DeferredTools: srv.GetDeferredTools(),
			AuthURL:       srv.GetAuthUrl(),
		})
	}
	return out, nil
}

// MCPAction asks the daemon to reconnect one server, enable or disable it, or
// change whether one of its tools is deferred.
func (c *Client) MCPAction(ctx context.Context, sessionID, server, action, tool string, enabled bool) error {
	return c.mcpAction(ctx, sessionID, server, action, tool, "", enabled)
}

func (c *Client) MCPActionToken(ctx context.Context, sessionID, server, action, tool, token string, enabled bool) error {
	return c.mcpAction(ctx, sessionID, server, action, tool, token, enabled)
}

func (c *Client) mcpAction(ctx context.Context, sessionID, server, action, tool, token string, enabled bool) error {
	rpcLog.Infof("mcp action session=%s server=%s action=%s", sessionID, server, action)
	if _, err := c.actions.MCPAction(ctx, &pb.MCPActionRequest{
		SessionId: sessionID,
		Server:    server,
		Action:    action,
		Tool:      tool,
		Enabled:   enabled,
		Token:     token,
	}); err != nil {
		rpcLog.Warnf("mcp action: %v", err)
		return err
	}
	return nil
}

func (c *Client) MCPAdd(ctx context.Context, sessionID string, spec protocol.MCPAddSpec) error {
	rpcLog.Infof("mcp add session=%s server=%s", sessionID, spec.Name)
	if _, err := c.actions.MCPAdd(ctx, &pb.MCPAddRequest{
		SessionId: sessionID, Name: spec.Name, Url: spec.URL, Command: spec.Command, Args: spec.Args,
		Env: spec.Env, Headers: spec.Headers, Cwd: spec.Cwd, Description: spec.Description,
		DeferredAll: spec.DeferredAll, HasDeferred: spec.HasDeferred, DeferredTools: spec.DeferredTools,
		Enabled: spec.Enabled, Scope: spec.Scope,
	}); err != nil {
		rpcLog.Warnf("mcp add: %v", err)
		return err
	}
	return nil
}

// DrainQueue removes every queued prompt behind the running turn and returns
// them joined, so the screen can put them back into its draft.
func (c *Client) DrainQueue(ctx context.Context, sessionID string) (string, error) {
	rpcLog.Infof("drain queue session=%s", sessionID)
	resp, err := c.actions.DrainQueue(ctx, &pb.DrainQueueRequest{SessionId: sessionID})
	if err != nil {
		rpcLog.Warnf("drain queue: %v", err)
		return "", err
	}
	return resp.GetText(), nil
}

// Cancel asks the server to stop the session's running turn. The turn ends
// with TopicTurnCanceled on the agent channel.
func (c *Client) Cancel(ctx context.Context, sessionID string) error {
	rpcLog.Infof("cancel turn session=%s", sessionID)
	if _, err := c.actions.Cancel(ctx, &pb.CancelRequest{SessionId: sessionID}); err != nil {
		rpcLog.Warnf("cancel: %v", err)
		return err
	}
	return nil
}
