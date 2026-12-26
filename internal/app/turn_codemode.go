package app

import (
	"context"
	"encoding/json"

	oxruntime "github.com/bluespada/ox/internal/runtime"
	"github.com/bluespada/ox/internal/schema/transport"
)

// leasedCodemode adapts a runtime.Lease to agent.Tool. Each Call hops to the
// slot goroutine with the lease's CodemodeTool, so the tool stays pinned to
// that goroutine for the whole turn and globalThis JS state persists across
// the turn's codemode calls.
type leasedCodemode struct {
	lease *oxruntime.Lease
}

func (c *leasedCodemode) Definition() transport.Tool {
	var def transport.Tool
	_ = c.lease.Eval(context.Background(), func(tool *oxruntime.CodemodeTool) error {
		def = tool.Definition()
		return nil
	})
	return def
}

func (c *leasedCodemode) Call(ctx context.Context, arguments json.RawMessage) (string, error) {
	var (
		result string
		err    error
	)
	waitErr := c.lease.Eval(ctx, func(tool *oxruntime.CodemodeTool) error {
		result, err = tool.Call(ctx, arguments)
		return nil
	})
	if waitErr != nil {
		return "", waitErr
	}
	return result, err
}
