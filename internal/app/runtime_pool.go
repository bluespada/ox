package app

import (
	"context"
	"encoding/json"
	"runtime"

	"github.com/bluespada/ox/internal/core/agent"
	oxruntime "github.com/bluespada/ox/internal/runtime"
	schematools "github.com/bluespada/ox/internal/schema/tools"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tools"
	"github.com/bluespada/ox/internal/workpool"
)

// runtimeLayer is the app's bounded execution layer: the blocking worker pool
// and the QuickJS slot manager. Both are sized once from the settings
// snapshot and closed on shutdown.
type runtimeLayer struct {
	pool  *workpool.Pool
	slots *oxruntime.Manager
}

// runtimeLayer returns the app's execution layer, building it on first use.
func (a *App) runtimeLayer() *runtimeLayer {
	a.poolOnce.Do(func() {
		size, slots, reserve := a.poolSettings()
		a.layer = &runtimeLayer{
			pool:  workpool.New(workpool.Options{Size: size, Reserve: reserve}),
			slots: oxruntime.NewManager(slots),
		}
	})
	return a.layer
}

// poolSettings reads the pool size and slot count from the settings
// snapshot, falling back to the plan defaults.
func (a *App) poolSettings() (size, slots, reserve int) {
	workers := runtime.GOMAXPROCS(0)
	size = 2 * workers
	slots = max(1, workers)
	reserve = workpool.DefaultReserve
	if snapshot := a.currentSnapshot(); snapshot != nil && snapshot.Settings != nil && snapshot.Settings.Runtime != nil {
		settings := snapshot.Settings.Runtime
		if settings.PoolSize > 0 {
			size = settings.PoolSize
		}
		if settings.Slots > 0 {
			slots = settings.Slots
		}
	}
	if reserve >= size {
		reserve = size - 1
	}
	return size, slots, reserve
}

// closeRuntime closes the slots then the pool, so no borrowed slot outlives
// its worker.
func (a *App) closeRuntime() {
	if a.layer == nil {
		return
	}
	ctx := context.Background()
	_ = a.layer.slots.Close(ctx)
	_ = a.layer.pool.Close(ctx)
}

// pooledTool runs the wrapped tool's Call on the blocking pool, so a slow
// shell call holds one worker and never the agent goroutine.
type pooledTool struct {
	tool tools.Tool
	pool *workpool.Pool
}

func (p pooledTool) Definition() schematools.Tool { return p.tool.Definition() }

func (p pooledTool) Call(ctx context.Context, arguments json.RawMessage) (any, error) {
	var (
		result any
		err    error
		done   = make(chan struct{})
	)
	submitErr := p.pool.SubmitBlocking(ctx, func(callCtx context.Context) error {
		result, err = p.tool.Call(callCtx, arguments)
		close(done)
		return nil
	})
	if submitErr != nil {
		return nil, submitErr
	}
	select {
	case <-done:
		return result, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// poolTools wraps every tool so its Call runs on the blocking pool.
func (a *App) poolTools(list []tools.Tool) []tools.Tool {
	pool := a.runtimeLayer().pool
	out := make([]tools.Tool, 0, len(list))
	for _, tool := range list {
		out = append(out, pooledTool{tool: tool, pool: pool})
	}
	return out
}

// pooledStream runs the provider stream's open and each read on the short
// class of the pool, so provider framing never waits behind blocking work.
func (a *App) pooledStream(stream agent.StreamFunc) agent.StreamFunc {
	pool := a.runtimeLayer().pool
	return func(ctx context.Context, req *transport.Request) (transport.Stream, error) {
		var (
			opened  transport.Stream
			openErr error
			done    = make(chan struct{})
		)
		if submitErr := pool.Submit(ctx, func(callCtx context.Context) error {
			opened, openErr = stream(callCtx, req)
			close(done)
			return nil
		}); submitErr != nil {
			return nil, submitErr
		}
		select {
		case <-done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if openErr != nil {
			return nil, openErr
		}
		return pooledStream{stream: opened, pool: pool, ctx: ctx}, nil
	}
}

// pooledStream reads frames on the pool's short class and closes the
// underlying stream.
type pooledStream struct {
	stream transport.Stream
	pool   *workpool.Pool
	ctx    context.Context
}

func (s pooledStream) Next() (transport.Event, error) {
	var (
		ev  transport.Event
		err error
	)
	done := make(chan struct{})
	if submitErr := s.pool.Submit(s.ctx, func(context.Context) error {
		ev, err = s.stream.Next()
		close(done)
		return nil
	}); submitErr != nil {
		return transport.Event{}, submitErr
	}
	select {
	case <-done:
		return ev, err
	case <-s.ctx.Done():
		return transport.Event{}, s.ctx.Err()
	}
}

func (s pooledStream) Close() error { return s.stream.Close() }
