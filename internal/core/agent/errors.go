package agent

import "errors"

// ErrUnknownTool reports a model tool call naming a tool that is not configured.
var ErrUnknownTool = errors.New("agent: unknown tool")
