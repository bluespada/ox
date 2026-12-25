package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
	schematools "github.com/bluespada/ox/internal/schema/tools"
)

type allocProbeTool struct {
	result string
	err    error
	boxed  any
}

func (allocProbeTool) Definition() schematools.Tool { return schematools.Tool{Name: "probe"} }

func (p allocProbeTool) Call(context.Context, json.RawMessage) (any, error) {
	if p.boxed != nil {
		return p.boxed, p.err
	}
	return p.result, p.err
}

func TestShouldNotAllocateWhenPooledToolCallRuns(t *testing.T) {
	a := newPoolApp(t)
	pooled := newPooledTool(allocProbeTool{boxed: "ok"}, a.runtimeLayer().pool)
	args := json.RawMessage("{\"x\":1}")
	allocs := testing.AllocsPerRun(200, func() {
		if _, err := pooled.Call(context.Background(), args); err != nil {
			t.Fatalf("Call() error = %v", err)
		}
	})
	if allocs != 0 {
		t.Errorf("allocs per pooledTool.Call = %v, want 0", allocs)
	}
}

type allocProbeStream struct{}

func (allocProbeStream) Next() (transport.Event, error) { return transport.Event{Type: "done"}, nil }
func (allocProbeStream) Close() error                   { return nil }

func TestShouldNotAllocateWhenPooledStreamOpens(t *testing.T) {
	a := newPoolApp(t)
	fn := a.pooledStream(func(context.Context, *transport.Request) (transport.Stream, error) {
		return allocProbeStream{}, nil
	})
	req := &transport.Request{}
	allocs := testing.AllocsPerRun(200, func() {
		s, err := fn(context.Background(), req)
		if err != nil {
			t.Fatalf("stream open error = %v", err)
		}
		if _, err := s.Next(); err != nil {
			t.Fatalf("Next() error = %v", err)
		}
		if err := s.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
	})
	if allocs != 0 {
		t.Errorf("allocs per pooledStream open+Next = %v, want 0", allocs)
	}
}

func TestShouldReturnExactToolErrorWhenPooledToolFails(t *testing.T) {
	a := newPoolApp(t)
	wantErr := errors.New("boom")
	pooled := newPooledTool(allocProbeTool{err: wantErr}, a.runtimeLayer().pool)

	got, err := pooled.Call(context.Background(), json.RawMessage("{}"))

	if !errors.Is(err, wantErr) {
		t.Errorf("Call() error = %v, want %v", err, wantErr)
	}
	if got != "" {
		t.Errorf("Call() result = %q, want empty", got)
	}
}

func TestShouldReturnContextErrorWhenPooledToolCallCanceled(t *testing.T) {
	a := newPoolApp(t)
	blocked := make(chan struct{})
	t.Cleanup(func() { close(blocked) })
	tool := blockingProbeTool{blocked: blocked}
	pooled := newPooledTool(tool, a.runtimeLayer().pool)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := pooled.Call(ctx, json.RawMessage("{}"))

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Call() error = %v, want context.Canceled", err)
	}
}

type blockingProbeTool struct{ blocked chan struct{} }

func (blockingProbeTool) Definition() schematools.Tool { return schematools.Tool{Name: "block"} }
func (t blockingProbeTool) Call(ctx context.Context, _ json.RawMessage) (any, error) {
	select {
	case <-t.blocked:
		return "done", nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestShouldReturnStreamOpenErrorWhenPooledStreamOpenFails(t *testing.T) {
	a := newPoolApp(t)
	wantErr := errors.New("open boom")
	fn := a.pooledStream(func(context.Context, *transport.Request) (transport.Stream, error) {
		return nil, wantErr
	})

	_, err := fn(context.Background(), &transport.Request{})

	if !errors.Is(err, wantErr) {
		t.Errorf("open error = %v, want %v", err, wantErr)
	}
}
