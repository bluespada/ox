package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

type shutdownTask struct {
	started chan struct{}
	release chan struct{}
}

func (t shutdownTask) Run(context.Context) error {
	if t.started != nil {
		close(t.started)
	}
	if t.release != nil {
		<-t.release
	}
	return nil
}

func TestShouldDrainPoolWhenShutdown(t *testing.T) {
	p := NewPool(PoolOptions{Size: 1, Reserve: 0})
	done := make(chan struct{}, 1)
	job := &PoolJob{Task: shutdownTask{}, Done: done}
	if err := p.Submit(context.Background(), job); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	select {
	case <-done:
	default:
		t.Fatal("Shutdown returned before the queued job ran")
	}
}

func TestShouldReturnDeadlineWhenPoolShutdownExceedsContext(t *testing.T) {
	p := NewPool(PoolOptions{Size: 1, Reserve: 0})
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	job := &PoolJob{Task: shutdownTask{started: started, release: release}}
	if err := p.Submit(context.Background(), job); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := p.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown() error = %v, want context.DeadlineExceeded", err)
	}
}
