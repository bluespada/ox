package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	oxruntime "github.com/bluespada/ox/internal/runtime"
	schematools "github.com/bluespada/ox/internal/schema/tools"
)

type appFuncTask func(context.Context) error

func (f appFuncTask) Run(ctx context.Context) error { return f(ctx) }

func newPoolApp(t *testing.T) *App {
	t.Helper()
	a := &App{}
	t.Cleanup(a.closeRuntime)
	return a
}

func TestShouldServeShortWorkWhileBlockingToolsSaturate(t *testing.T) {
	a := newPoolApp(t)
	layer := a.runtimeLayer()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	for range layer.pool.Size() - layer.pool.Reserve() {
		if err := layer.pool.SubmitBlocking(context.Background(), &oxruntime.PoolJob{Task: appFuncTask(func(context.Context) error {
			<-release
			return nil
		})}); err != nil {
			t.Fatalf("SubmitBlocking() error = %v", err)
		}
	}
	time.Sleep(20 * time.Millisecond)

	start := time.Now()
	done := make(chan struct{}, 1)
	if err := layer.pool.Submit(context.Background(), &oxruntime.PoolJob{Task: appFuncTask(func(context.Context) error {
		done <- struct{}{}
		return nil
	})}); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("short job never ran while blocking tools were saturated")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("short job took %v, want it served promptly on a reserved worker", elapsed)
	}
}

func TestShouldWaitForBlockingTokenWhenAllTaken(t *testing.T) {
	a := newPoolApp(t)
	layer := a.runtimeLayer()
	release := make(chan struct{})
	for range layer.pool.Size() - layer.pool.Reserve() {
		if err := layer.pool.SubmitBlocking(context.Background(), &oxruntime.PoolJob{Task: appFuncTask(func(context.Context) error {
			<-release
			return nil
		})}); err != nil {
			t.Fatalf("SubmitBlocking() error = %v", err)
		}
	}
	time.Sleep(20 * time.Millisecond)

	waited := make(chan error, 1)
	go func() {
		waited <- layer.pool.SubmitBlocking(context.Background(), &oxruntime.PoolJob{Task: appFuncTask(func(context.Context) error { return nil })})
	}()
	select {
	case err := <-waited:
		t.Fatalf("extra SubmitBlocking returned %v before a token freed, want it to wait", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-waited:
		if err != nil {
			t.Fatalf("extra SubmitBlocking() error = %v once a token freed, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("extra SubmitBlocking never returned after a token freed")
	}
}

type fakePooledTool struct {
	name   string
	result string
}

func (f fakePooledTool) Definition() schematools.Tool {
	return schematools.Tool{Name: f.name}
}

func (f fakePooledTool) Call(context.Context, json.RawMessage) (any, error) {
	return f.result, nil
}

func TestShouldRunToolCallThroughPoolWhenPooled(t *testing.T) {
	a := newPoolApp(t)
	pooled := newPooledTool(fakePooledTool{name: "echo", result: "ok"}, a.runtimeLayer().pool)

	got, err := pooled.Call(context.Background(), json.RawMessage("{\"x\":1}"))

	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if got != "ok" {
		t.Errorf("Call() = %v, want ok", got)
	}
}

func TestShouldPreserveDefinitionWhenToolIsPooled(t *testing.T) {
	a := newPoolApp(t)
	tool := fakePooledTool{name: "echo", result: "ok"}
	pooled := newPooledTool(tool, a.runtimeLayer().pool)

	if got := pooled.Definition().Name; got != "echo" {
		t.Errorf("Definition().Name = %q, want echo", got)
	}
}
