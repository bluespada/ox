package transport

import (
	"context"

	pb "github.com/bluespada/ox/internal/protobuf/v1"
)

// Actions is the server-side unary path for client requests that need an
// answer, such as submitting a prompt. SubmitInput returns the sequence the
// server assigned to the accepted input.
type Actions interface {
	SubmitInput(ctx context.Context, agentID, sessionID, text string) (uint64, error)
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
