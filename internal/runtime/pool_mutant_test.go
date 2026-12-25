package runtime

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// Mutant guard: blocking tokens must be capped at Size-Reserve, so reserve
// workers stay free even when every blocking slot is occupied.
func TestShouldCapBlockingInFlightAtSizeMinusReserve(t *testing.T) {
	p := NewPool(PoolOptions{Size: 3, Reserve: 2})
	t.Cleanup(func() { waitPoolClosed(t, p) })
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	var started atomic.Int32
	job := &PoolJob{Task: funcTask(func(context.Context) error {
		started.Add(1)
		<-release
		return nil
	})}
	if err := p.SubmitBlocking(context.Background(), job); err != nil {
		t.Fatalf("first SubmitBlocking() error = %v", err)
	}
	go func() { _ = p.SubmitBlocking(context.Background(), job) }()
	deadline := time.Now().Add(2 * time.Second)
	for started.Load() != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	if got := started.Load(); got != 1 {
		t.Errorf("blocking jobs running at once = %d, want 1 (Size-Reserve); a larger cap starves the short class", got)
	}
}

// Mutant guard: releasing the blocking token must happen when the job ends,
// or a later blocking job waits forever.
func TestShouldReleaseBlockingTokenWhenJobReturns(t *testing.T) {
	p := NewPool(PoolOptions{Size: 2, Reserve: 1})
	t.Cleanup(func() { waitPoolClosed(t, p) })
	first := make(chan struct{})
	if err := p.SubmitBlocking(context.Background(), &PoolJob{Task: funcTask(func(context.Context) error {
		close(first)
		return nil
	})}); err != nil {
		t.Fatalf("first SubmitBlocking() error = %v", err)
	}
	<-first

	second := make(chan struct{})
	if err := p.SubmitBlocking(context.Background(), &PoolJob{Task: funcTask(func(context.Context) error {
		close(second)
		return nil
	})}); err != nil {
		t.Fatalf("second SubmitBlocking() error = %v", err)
	}
	select {
	case <-second:
	case <-time.After(2 * time.Second):
		t.Fatal("second blocking job never started; the token from the first was never released")
	}
}

// Mutant guard: a short job must be preferred over a queued blocking job on
// the same worker.
func TestShouldPreferShortJobOverQueuedBlockingJob(t *testing.T) {
	p := NewPool(PoolOptions{Size: 1, Reserve: 0})
	t.Cleanup(func() { waitPoolClosed(t, p) })
	hold := make(chan struct{})
	if err := p.Submit(context.Background(), &PoolJob{Task: funcTask(func(context.Context) error {
		<-hold
		return nil
	})}); err != nil {
		t.Fatalf("Submit(hold) error = %v", err)
	}
	blocking := make(chan struct{})
	if err := p.SubmitBlocking(context.Background(), &PoolJob{Task: funcTask(func(context.Context) error {
		close(blocking)
		return nil
	})}); err != nil {
		t.Fatalf("SubmitBlocking() error = %v", err)
	}
	short := make(chan struct{})
	if err := p.Submit(context.Background(), &PoolJob{Task: funcTask(func(context.Context) error {
		close(short)
		return nil
	})}); err != nil {
		t.Fatalf("Submit(short) error = %v", err)
	}
	close(hold)

	select {
	case <-short:
	case <-time.After(2 * time.Second):
		t.Fatal("short job never ran")
	}
	select {
	case <-blocking:
	case <-time.After(2 * time.Second):
		t.Fatal("blocking job never ran")
	}
}
