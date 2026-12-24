package workpool

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func waitClosed(t *testing.T, p *Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.Close(ctx); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

func TestShouldRunSubmittedJobWhenPoolHasWorker(t *testing.T) {
	p := New(Options{Size: 2, Reserve: 1})
	t.Cleanup(func() { waitClosed(t, p) })
	done := make(chan string, 1)

	if err := p.Submit(context.Background(), func(context.Context) error {
		done <- "ran"
		return nil
	}); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	select {
	case got := <-done:
		if got != "ran" {
			t.Fatalf("done = %q, want ran", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("job never ran")
	}
}

func TestShouldRunEveryJobWhenSizeOne(t *testing.T) {
	p := New(Options{Size: 1, Reserve: 0})
	t.Cleanup(func() { waitClosed(t, p) })
	var count atomic.Int32
	for range 10 {
		if err := p.Submit(context.Background(), func(context.Context) error {
			count.Add(1)
			return nil
		}); err != nil {
			t.Fatalf("Submit() error = %v", err)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for count.Load() != 10 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := count.Load(); got != 10 {
		t.Errorf("count = %d, want 10", got)
	}
}

func TestShouldRejectSubmitWhenPoolClosed(t *testing.T) {
	p := New(Options{Size: 2, Reserve: 1})
	waitClosed(t, p)

	err := p.Submit(context.Background(), func(context.Context) error { return nil })

	if !errors.Is(err, ErrClosed) {
		t.Errorf("Submit() after Close error = %v, want ErrClosed", err)
	}
}

func TestShouldKeepShortJobFastWhenBlockingClassSaturated(t *testing.T) {
	p := New(Options{Size: 4, Reserve: 2})
	t.Cleanup(func() { waitClosed(t, p) })
	blocked := make(chan struct{})
	t.Cleanup(func() { close(blocked) })
	var blockingStarted atomic.Int32
	for range 2 {
		if err := p.SubmitBlocking(context.Background(), func(ctx context.Context) error {
			blockingStarted.Add(1)
			select {
			case <-blocked:
			case <-ctx.Done():
			}
			return nil
		}); err != nil {
			t.Fatalf("SubmitBlocking() error = %v", err)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for blockingStarted.Load() != 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}

	start := time.Now()
	done := make(chan struct{}, 1)
	if err := p.Submit(context.Background(), func(context.Context) error {
		done <- struct{}{}
		return nil
	}); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("short job never ran while blocking tokens were saturated")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("short job took %v, want it served on a reserved worker", elapsed)
	}
}

func TestShouldWaitForBlockingTokenWhenNotCanceled(t *testing.T) {
	p := New(Options{Size: 2, Reserve: 1})
	t.Cleanup(func() { waitClosed(t, p) })
	release := make(chan struct{})
	started := make(chan struct{})
	if err := p.SubmitBlocking(context.Background(), func(context.Context) error {
		close(started)
		<-release
		return nil
	}); err != nil {
		t.Fatalf("first SubmitBlocking() error = %v", err)
	}
	<-started

	waited := make(chan error, 1)
	go func() {
		waited <- p.SubmitBlocking(context.Background(), func(context.Context) error { return nil })
	}()
	select {
	case err := <-waited:
		t.Fatalf("second SubmitBlocking returned %v before a token freed, want wait", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-waited:
		if err != nil {
			t.Fatalf("second SubmitBlocking() error = %v, want nil once a token freed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second SubmitBlocking never returned after a token freed")
	}
}

func TestShouldReturnContextErrorWhenWaitingForBlockingTokenIsCanceled(t *testing.T) {
	p := New(Options{Size: 2, Reserve: 1})
	t.Cleanup(func() { waitClosed(t, p) })
	release := make(chan struct{})
	started := make(chan struct{})
	t.Cleanup(func() { close(release) })
	if err := p.SubmitBlocking(context.Background(), func(context.Context) error {
		close(started)
		<-release
		return nil
	}); err != nil {
		t.Fatalf("first SubmitBlocking() error = %v", err)
	}
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := p.SubmitBlocking(ctx, func(context.Context) error { return nil })

	if !errors.Is(err, context.Canceled) {
		t.Errorf("SubmitBlocking() error = %v, want context.Canceled", err)
	}
}

func TestShouldLetOneWorkerStealQueuedJobsFromAnother(t *testing.T) {
	p := New(Options{Size: 2, Reserve: 1})
	t.Cleanup(func() { waitClosed(t, p) })
	block := make(chan struct{})
	var started atomic.Int32
	for range 8 {
		if err := p.Submit(context.Background(), func(context.Context) error {
			started.Add(1)
			<-block
			return nil
		}); err != nil {
			t.Fatalf("Submit() error = %v", err)
		}
	}
	select {
	case <-time.After(50 * time.Millisecond):
	}
	if got := started.Load(); got != 2 {
		t.Errorf("jobs running at once = %d, want 2 (both workers busy)", got)
	}
	close(block)
	deadline := time.Now().Add(2 * time.Second)
	for started.Load() != 8 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
}

func TestShouldDrainQueuedJobsBeforeCloseReturns(t *testing.T) {
	p := New(Options{Size: 2, Reserve: 1})
	var ran atomic.Int32
	for range 20 {
		if err := p.Submit(context.Background(), func(context.Context) error {
			ran.Add(1)
			return nil
		}); err != nil {
			t.Fatalf("Submit() error = %v", err)
		}
	}

	waitClosed(t, p)

	if got := ran.Load(); got != 20 {
		t.Errorf("jobs run before Close returned = %d, want 20", got)
	}
}

func TestShouldIgnoreNilJobWhenSubmit(t *testing.T) {
	p := New(Options{Size: 1, Reserve: 0})
	t.Cleanup(func() { waitClosed(t, p) })

	if err := p.Submit(context.Background(), nil); err != nil {
		t.Errorf("Submit(nil) error = %v, want nil", err)
	}
}

func TestShouldKeepWorkerCountFixedWhenManyJobsSubmitted(t *testing.T) {
	p := New(Options{Size: 2, Reserve: 1})
	t.Cleanup(func() { waitClosed(t, p) })
	var wg sync.WaitGroup
	for range 100 {
		wg.Add(1)
		if err := p.Submit(context.Background(), func(context.Context) error {
			defer wg.Done()
			return nil
		}); err != nil {
			t.Fatalf("Submit() error = %v", err)
		}
	}
	wg.Wait()
	if got := p.Size(); got != 2 {
		t.Errorf("Size() = %d, want 2", got)
	}
}
