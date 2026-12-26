package runtime

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// funcTask adapts a test closure to PoolTask.
type funcTask func(context.Context) error

func (f funcTask) Run(ctx context.Context) error { return f(ctx) }

func submitShort(t *testing.T, p *Pool, fn func(context.Context) error) error {
	t.Helper()
	return p.Submit(context.Background(), &PoolJob{Task: funcTask(fn)})
}

func submitBlocking(t *testing.T, p *Pool, fn func(context.Context) error) error {
	t.Helper()
	return p.SubmitBlocking(context.Background(), &PoolJob{Task: funcTask(fn)})
}

// waitPoolClosed closes p with a bounded context, failing the test if it hangs.
func waitPoolClosed(t *testing.T, p *Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.Close(ctx); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

func TestShouldRunSubmittedPoolJobWhenPoolHasWorker(t *testing.T) {
	p := NewPool(PoolOptions{Size: 2, Reserve: 1})
	t.Cleanup(func() { waitPoolClosed(t, p) })
	done := make(chan string, 1)

	if err := submitShort(t, p, func(context.Context) error {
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

func TestShouldRunEveryPoolJobWhenSizeOne(t *testing.T) {
	p := NewPool(PoolOptions{Size: 1, Reserve: 0})
	t.Cleanup(func() { waitPoolClosed(t, p) })
	var count atomic.Int32
	for range 10 {
		if err := submitShort(t, p, func(context.Context) error {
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

func TestShouldRejectPoolSubmitWhenPoolClosed(t *testing.T) {
	p := NewPool(PoolOptions{Size: 2, Reserve: 1})
	waitPoolClosed(t, p)

	err := p.Submit(context.Background(), &PoolJob{Task: funcTask(func(context.Context) error { return nil })})

	if !errors.Is(err, ErrPoolClosed) {
		t.Errorf("Submit() after Close error = %v, want ErrPoolClosed", err)
	}
}

func TestShouldKeepShortJobFastWhenBlockingClassSaturated(t *testing.T) {
	p := NewPool(PoolOptions{Size: 4, Reserve: 2})
	t.Cleanup(func() { waitPoolClosed(t, p) })
	blocked := make(chan struct{})
	t.Cleanup(func() { close(blocked) })
	var blockingStarted atomic.Int32
	for range 2 {
		if err := submitBlocking(t, p, func(ctx context.Context) error {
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
	if err := submitShort(t, p, func(context.Context) error {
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
	p := NewPool(PoolOptions{Size: 2, Reserve: 1})
	t.Cleanup(func() { waitPoolClosed(t, p) })
	release := make(chan struct{})
	started := make(chan struct{})
	if err := submitBlocking(t, p, func(context.Context) error {
		close(started)
		<-release
		return nil
	}); err != nil {
		t.Fatalf("first SubmitBlocking() error = %v", err)
	}
	<-started

	waited := make(chan error, 1)
	go func() {
		waited <- submitBlocking(t, p, func(context.Context) error { return nil })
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
	p := NewPool(PoolOptions{Size: 2, Reserve: 1})
	t.Cleanup(func() { waitPoolClosed(t, p) })
	release := make(chan struct{})
	started := make(chan struct{})
	t.Cleanup(func() { close(release) })
	if err := submitBlocking(t, p, func(context.Context) error {
		close(started)
		<-release
		return nil
	}); err != nil {
		t.Fatalf("first SubmitBlocking() error = %v", err)
	}
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := p.SubmitBlocking(ctx, &PoolJob{Task: funcTask(func(context.Context) error { return nil })})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("SubmitBlocking() error = %v, want context.Canceled", err)
	}
}

func TestShouldLetOnePoolWorkerStealQueuedJobsFromAnother(t *testing.T) {
	p := NewPool(PoolOptions{Size: 2, Reserve: 1})
	t.Cleanup(func() { waitPoolClosed(t, p) })
	block := make(chan struct{})
	var started atomic.Int32
	for range 8 {
		if err := submitShort(t, p, func(context.Context) error {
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

func TestShouldDrainQueuedPoolJobsBeforeCloseReturns(t *testing.T) {
	p := NewPool(PoolOptions{Size: 2, Reserve: 1})
	var ran atomic.Int32
	for range 20 {
		if err := submitShort(t, p, func(context.Context) error {
			ran.Add(1)
			return nil
		}); err != nil {
			t.Fatalf("Submit() error = %v", err)
		}
	}

	waitPoolClosed(t, p)

	if got := ran.Load(); got != 20 {
		t.Errorf("jobs run before Close returned = %d, want 20", got)
	}
}

func TestShouldIgnoreNilPoolJobWhenSubmit(t *testing.T) {
	p := NewPool(PoolOptions{Size: 1, Reserve: 0})
	t.Cleanup(func() { waitPoolClosed(t, p) })

	if err := p.Submit(context.Background(), nil); err != nil {
		t.Errorf("Submit(nil) error = %v, want nil", err)
	}
	if err := p.Submit(context.Background(), &PoolJob{}); err != nil {
		t.Errorf("Submit(empty) error = %v, want nil", err)
	}
}

func TestShouldKeepPoolWorkerCountFixedWhenManyJobsSubmitted(t *testing.T) {
	p := NewPool(PoolOptions{Size: 2, Reserve: 1})
	t.Cleanup(func() { waitPoolClosed(t, p) })
	var wg sync.WaitGroup
	for range 100 {
		wg.Add(1)
		if err := submitShort(t, p, func(context.Context) error {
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

func TestShouldDefaultPoolSizeWhenPoolOptionsZero(t *testing.T) {
	p := NewPool(PoolOptions{})
	t.Cleanup(func() { waitPoolClosed(t, p) })
	if got := p.Reserve(); got != DefaultReserve {
		t.Errorf("Reserve() = %d, want %d", got, DefaultReserve)
	}
	if got, want := p.Size(), DefaultWorkers(); got != want {
		t.Errorf("Size() = %d, want %d", got, want)
	}
}

func TestShouldFloorHalfOfCPUsWhenDefaultingWorkers(t *testing.T) {
	for _, tc := range []struct{ cpus, want int }{
		{0, 1}, {1, 1}, {3, 1}, {4, 2}, {10, 5}, {16, 8},
	} {
		if got := defaultWorkers(tc.cpus); got != tc.want {
			t.Errorf("defaultWorkers(%d) = %d, want %d", tc.cpus, got, tc.want)
		}
	}
}

func TestShouldClampPoolReserveBelowSize(t *testing.T) {
	p := NewPool(PoolOptions{Size: 2, Reserve: 5})
	t.Cleanup(func() { waitPoolClosed(t, p) })
	if got := p.Reserve(); got != 1 {
		t.Errorf("Reserve() = %d, want 1", got)
	}
}

// Probe of the allocate-free submit contract: a caller-owned job and task
// must add no allocations per Submit.
type poolProbeTask struct{ out *string }

func (t poolProbeTask) Run(context.Context) error { *t.out = "ok"; return nil }

func TestShouldNotAllocateWhenSubmittingPoolJob(t *testing.T) {
	p := NewPool(PoolOptions{Size: 2, Reserve: 1})
	t.Cleanup(func() { waitPoolClosed(t, p) })
	done := make(chan struct{}, 1)
	var out string
	job := &PoolJob{Task: poolProbeTask{out: &out}, Done: done}
	allocs := testing.AllocsPerRun(200, func() {
		if err := p.Submit(context.Background(), job); err != nil {
			t.Fatalf("Submit() error = %v", err)
		}
		<-done
	})
	if allocs != 0 {
		t.Errorf("allocs per Submit = %v, want 0", allocs)
	}
	if got := out; got != "ok" {
		t.Errorf("out = %q, want ok", got)
	}
}
