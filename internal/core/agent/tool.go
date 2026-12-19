package agent

import (
	"context"
	"encoding/json"

	"github.com/bluespada/ox/internal/schema/transport"
)

// Tool is one model-visible tool.
type Tool interface {
	// Definition describes the tool to the model.
	Definition() transport.Tool
	// Call runs the tool with JSON arguments and returns the result text.
	Call(ctx context.Context, arguments json.RawMessage) (string, error)
}
