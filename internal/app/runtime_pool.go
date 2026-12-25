package app

import (
	"context"
	"encoding/json"
	goruntime "runtime"
	"sync/atomic"

	"github.com/bluespada/ox/internal/core/agent"
	oxruntime "github.com/bluespada/ox/internal/runtime"
	schematools "github.com/bluespada/ox/internal/schema/tools"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tools"
)

// runtimeLayer is the app's bounded execution layer: the blocking worker pool
// and the QuickJS slot manager. Both are sized once from the settings
// snapshot and closed on shutdown.
type runtimeLayer struct {
	pool  *oxruntime.Pool
	slots *oxruntime.Manager
}

// runtimeLayer returns the app's execution layer, building it on first use.
func (a *App) runtimeLayer() *runtimeLayer {
	a.poolOnce.Do(func() {
		size, slots, reserve := a.poolSettings()
		a.layer = &runtimeLayer{
			pool:  oxruntime.NewPool(oxruntime.PoolOptions{Size: size, Reserve: reserve}),
			slots: oxruntime.NewManager(slots),
		}
	})
	return a.layer
}

// poolSettings reads the pool size and slot count from the settings
// snapshot, falling back to the plan defaults.
func (a *App) poolSettings() (size, slots, reserve int) {
	workers := goruntime.GOMAXPROCS(0)
	size = 2 * workers
	slots = max(1, workers)
	reserve = oxruntime.DefaultReserve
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

// waitDone waits for done or ctx, returning ctx.Err on cancel. A call that is
// canceled leaves its slot busy: the worker still owns it until it finishes,
// so it is never reused.
func waitDone(ctx context.Context, done <-chan struct{}) error {
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// pooledToolCall is the reusable submit slot for one pooledTool. It owns the
// result fields and the done channel, so a call allocates nothing while the
// slot is free. busy guards reuse: a call canceled mid-flight leaves the
// slot busy and the next call allocates a fresh one.
type pooledToolCall struct {
	busy   atomic.Bool
	tool   tools.Tool
	args   json.RawMessage
	result any
	err    error
	done   chan struct{}
	job    oxruntime.PoolJob
}

func newPooledToolCall() *pooledToolCall {
	return &pooledToolCall{done: make(chan struct{}, 1)}
}

// Run implements runtime.PoolTask on the pool worker.
func (c *pooledToolCall) Run(ctx context.Context) error {
	c.result, c.err = c.tool.Call(ctx, c.args)
	return nil
}

// pooledTool runs the wrapped tool's Call on the blocking pool, so a slow
// shell call holds one worker and never the agent goroutine.
type pooledTool struct {
	tool tools.Tool
	pool *oxruntime.Pool
	call *pooledToolCall
}

func newPooledTool(tool tools.Tool, pool *oxruntime.Pool) pooledTool {
	return pooledTool{tool: tool, pool: pool, call: newPooledToolCall()}
}

func (p pooledTool) Definition() schematools.Tool { return p.tool.Definition() }

func (p pooledTool) Call(ctx context.Context, arguments json.RawMessage) (any, error) {
	c := p.call
	if c == nil || !c.busy.CompareAndSwap(false, true) {
		c = newPooledToolCall()
		c.busy.Store(true)
	}
	c.tool, c.args, c.result, c.err = p.tool, arguments, nil, nil
	c.job = oxruntime.PoolJob{Ctx: ctx, Task: c, Done: c.done}
	if err := p.pool.SubmitBlocking(ctx, &c.job); err != nil {
		c.busy.Store(false)
		return nil, err
	}
	if err := waitDone(ctx, c.done); err != nil {
		return nil, err
	}
	result, err := c.result, c.err
	c.busy.Store(false)
	return result, err
}

// poolTools wraps every tool so its Call runs on the blocking pool.
func (a *App) poolTools(list []tools.Tool) []tools.Tool {
	pool := a.runtimeLayer().pool
	out := make([]tools.Tool, 0, len(list))
	for _, tool := range list {
		out = append(out, newPooledTool(tool, pool))
	}
	return out
}

// streamOpenCall is the reusable PoolTask for opening a provider stream.
type streamOpenCall struct {
	busy   atomic.Bool
	fn     agent.StreamFunc
	req    *transport.Request
	opened transport.Stream
	err    error
	done   chan struct{}
	job    oxruntime.PoolJob
}

func (c *streamOpenCall) Run(ctx context.Context) error {
	c.opened, c.err = c.fn(ctx, c.req)
	return nil
}

// streamNextCall is the reusable PoolTask for reading one stream frame.
type streamNextCall struct {
	busy   atomic.Bool
	stream transport.Stream
	ev     transport.Event
	err    error
	done   chan struct{}
	job    oxruntime.PoolJob
}

func (c *streamNextCall) Run(context.Context) error {
	c.ev, c.err = c.stream.Next()
	return nil
}

// pooledStreamHolder owns the reusable tasks and the pooledStream returned
// for each open of one provider stream function.
type pooledStreamHolder struct {
	pool *oxruntime.Pool
	fn   agent.StreamFunc
	open streamOpenCall
	next streamNextCall
	out  pooledStream
	busy atomic.Bool
}

// pooledStream runs the provider stream's open and each read on the short
// class of the pool, so provider framing never waits behind blocking work.
func (a *App) pooledStream(stream agent.StreamFunc) agent.StreamFunc {
	pool := a.runtimeLayer().pool
	h := &pooledStreamHolder{pool: pool, fn: stream}
	h.open.fn = stream
	h.open.done = make(chan struct{}, 1)
	h.next.done = make(chan struct{}, 1)
	h.out.holder = h
	return func(ctx context.Context, req *transport.Request) (transport.Stream, error) {
		c := &h.open
		if !c.busy.CompareAndSwap(false, true) {
			c = &streamOpenCall{fn: stream, done: make(chan struct{}, 1), busy: atomic.Bool{}}
			c.busy.Store(true)
		}
		c.req, c.opened, c.err = req, nil, nil
		c.job = oxruntime.PoolJob{Ctx: ctx, Task: c, Done: c.done}
		if err := pool.Submit(ctx, &c.job); err != nil {
			c.busy.Store(false)
			return nil, err
		}
		if err := waitDone(ctx, c.done); err != nil {
			return nil, err
		}
		opened, err := c.opened, c.err
		c.busy.Store(false)
		if err != nil {
			return nil, err
		}
		return h.acquire(ctx, opened), nil
	}
}

// acquire returns the holder's pooledStream, or a fresh one when the holder's
// stream is already in use.
func (h *pooledStreamHolder) acquire(ctx context.Context, opened transport.Stream) *pooledStream {
	if h.busy.CompareAndSwap(false, true) {
		h.out.stream = opened
		h.out.ctx = ctx
		return &h.out
	}
	return &pooledStream{holder: h, stream: opened, ctx: ctx}
}

// pooledStream reads frames on the pool's short class and closes the
// underlying stream.
type pooledStream struct {
	holder *pooledStreamHolder
	stream transport.Stream
	ctx    context.Context
}

func (s *pooledStream) Next() (transport.Event, error) {
	h := s.holder
	c := &h.next
	if !c.busy.CompareAndSwap(false, true) {
		c = &streamNextCall{done: make(chan struct{}, 1)}
		c.busy.Store(true)
	}
	c.stream, c.ev, c.err = s.stream, transport.Event{}, nil
	c.job = oxruntime.PoolJob{Ctx: s.ctx, Task: c, Done: c.done}
	if err := h.pool.Submit(s.ctx, &c.job); err != nil {
		c.busy.Store(false)
		return transport.Event{}, err
	}
	if err := waitDone(s.ctx, c.done); err != nil {
		return transport.Event{}, err
	}
	ev, err := c.ev, c.err
	c.busy.Store(false)
	return ev, err
}

func (s *pooledStream) Close() error {
	err := s.stream.Close()
	if s.holder != nil && &s.holder.out == s {
		s.holder.busy.Store(false)
	}
	return err
}
