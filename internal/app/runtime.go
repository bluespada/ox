package app

import (
	"context"
	"encoding/json"
	"io"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/runtime"
	"github.com/bluespada/ox/internal/tools"
	"github.com/bluespada/ox/internal/tools/edit"
	"github.com/bluespada/ox/internal/tools/read"
	"github.com/bluespada/ox/internal/tools/shell"
	"github.com/bluespada/ox/internal/tools/write"
)

// runtimeService owns the process's execution runtime from start to shutdown.
type runtimeService struct {
	cwd     string
	manager *runtime.Manager
}

func newRuntimeService(cwd string) *runtimeService {
	return &runtimeService{cwd: cwd, manager: runtime.NewManager(0)}
}

func (r *runtimeService) shutdown() {
	_ = r.manager.Shutdown(nil) //nolint:staticcheck // nil waits on the runtime's bounded shutdown timeout
}

func (r *runtimeService) functions() []tools.Function {
	var list []tools.Function
	list = append(list, shell.New(r.cwd, config.DefaultShell())...)
	list = append(list, read.New(r.cwd)...)
	list = append(list, write.New(r.cwd)...)
	list = append(list, edit.New(r.cwd)...)
	return list
}

func (r *runtimeService) borrow(ctx context.Context, out io.Writer) (agent.ModelTool, func(), error) {
	functions := r.functions()
	lease, release, err := r.manager.Borrow(ctx, func() *runtime.CodemodeTool {
		options := runtime.DefaultOptions()
		options.CWD = r.cwd
		options.Stdout = out
		options.Stderr = out
		return runtime.NewCodemodeTool(&options, out, functions...)
	})
	if err != nil {
		return nil, nil, err
	}
	return &leasedCodemode{lease: lease}, release, nil
}

// leasedCodemode adapts a runtime lease to an agent model tool.
type leasedCodemode struct {
	lease *runtime.Lease
}

func (c *leasedCodemode) Definition() protocol.ToolDefinition {
	var def protocol.ToolDefinition
	_ = c.lease.Eval(context.Background(), func(tool *runtime.CodemodeTool) error {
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
	waitErr := c.lease.Eval(ctx, func(tool *runtime.CodemodeTool) error {
		result, err = tool.Call(ctx, arguments)
		return nil
	})
	if waitErr != nil {
		return "", waitErr
	}
	return result, err
}
