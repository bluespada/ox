package agent

import (
	"context"
	"encoding/json"

	"github.com/bluespada/ox/internal/protocol"
)

// ModelTool is one model-visible tool.
type ModelTool interface {
	// Definition describes the tool to the model.
	Definition() protocol.ToolDefinition
	// Call runs the tool with JSON arguments and returns the result text.
	Call(ctx context.Context, arguments json.RawMessage) (string, error)
}
