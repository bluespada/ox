package runtime

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"
)

func goroutineCount() int { return runtime.NumGoroutine() }

func newTestManager(size int) *Manager { return NewManager(size) }

func testBuild() *CodemodeTool {
	opts := DefaultOptions()
	return NewCodemodeTool(&opts, nil)
}

func evalCode(t *testing.T, lease *Lease, code string) string {
	t.Helper()
	var out string
	err := lease.Eval(context.Background(), func(tool *CodemodeTool) error {
		got, callErr := callCodemode(t, tool, context.Background(), code, 0)
		out = got
		return callErr
	})
	if err != nil {
		t.Fatalf("Eval error: %v", err)
	}
	return out
}

func TestShouldPreserveTopLevelStateWhenSameLeaseEvalsTwice(t *testing.T) {
	m := newTestManager(1)
	t.Cleanup(func() { _ = m.Close(context.Background()) })
	lease, release, err := m.Borrow(context.Background(), testBuild)
	if err != nil {
		t.Fatalf("Borrow() error = %v", err)
	}
	defer release()

	if got := evalCode(t, lease, "globalThis.answer = 41; 1"); got != "1" {
		t.Fatalf("first eval = %q, want 1", got)
	}
	if got := evalCode(t, lease, "answer + 1"); got != "42" {
		t.Fatalf("second eval = %q, want 42 from the same slot's JS state", got)
	}
}

func TestShouldWaitForReleasedSlotWhenBorrowedTwice(t *testing.T) {
	m := newTestManager(1)
	t.Cleanup(func() { _ = m.Close(context.Background()) })
	_, release, err := m.Borrow(context.Background(), testBuild)
	if err != nil {
		t.Fatalf("first Borrow() error = %v", err)
	}

	got := make(chan *Lease, 1)
	go func() {
		lease, secondRelease, borrowErr := m.Borrow(context.Background(), testBuild)
		if borrowErr == nil {
			secondRelease()
		}
		got <- lease
	}()
	select {
	case <-got:
		t.Fatal("second Borrow returned before the first slot was released")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	select {
	case lease := <-got:
		if lease == nil {
			t.Fatal("second Borrow error after release, want a lease")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second Borrow never returned after the slot was released")
	}
}

func TestShouldReturnContextErrorWhenBorrowIsCanceled(t *testing.T) {
	m := newTestManager(1)
	t.Cleanup(func() { _ = m.Close(context.Background()) })
	_, release, err := m.Borrow(context.Background(), testBuild)
	if err != nil {
		t.Fatalf("first Borrow() error = %v", err)
	}
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err = m.Borrow(ctx, testBuild)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Borrow() error = %v, want context.Canceled", err)
	}
}

func TestShouldCloseEverySlotWhenManagerClosed(t *testing.T) {
	m := newTestManager(2)
	lease, release, err := m.Borrow(context.Background(), testBuild)
	if err != nil {
		t.Fatalf("Borrow() error = %v", err)
	}
	defer release()

	if err := m.Close(context.Background()); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if err := lease.Eval(context.Background(), func(*CodemodeTool) error { return nil }); !errors.Is(err, ErrSlotsClosed) {
		t.Errorf("Eval after Close error = %v, want ErrSlotsClosed", err)
	}
}

func TestShouldHaveNoGoroutineLeftWhenManagerClosed(t *testing.T) {
	before := goroutineCount()
	m := newTestManager(2)
	lease, release, err := m.Borrow(context.Background(), testBuild)
	if err != nil {
		t.Fatalf("Borrow() error = %v", err)
	}
	release()
	_ = lease
	_ = m.Close(context.Background())
	deadline := time.Now().Add(2 * time.Second)
	for goroutineCount() > before && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if after := goroutineCount(); after > before {
		t.Errorf("goroutines %d -> %d after Close, want no leak", before, after)
	}
}

func TestShouldServeAllBorrowersWhenTwoSlotsShareLoad(t *testing.T) {
	m := newTestManager(2)
	t.Cleanup(func() { _ = m.Close(context.Background()) })
	var wg sync.WaitGroup
	for range 2 {
		lease, release, err := m.Borrow(context.Background(), testBuild)
		if err != nil {
			t.Fatalf("Borrow() error = %v", err)
		}
		wg.Add(1)
		go func(l *Lease, r func()) {
			defer wg.Done()
			defer r()
			_ = l.Eval(context.Background(), func(tool *CodemodeTool) error {
				_, _ = callCodemode(t, tool, context.Background(), "1+1", 0)
				return nil
			})
		}(lease, release)
	}
	wg.Wait()
}

func TestShouldCloseLeaseToolWhenReleaseRuns(t *testing.T) {
	m := newTestManager(1)
	t.Cleanup(func() { _ = m.Close(context.Background()) })
	var first *CodemodeTool
	lease, release, err := m.Borrow(context.Background(), func() *CodemodeTool {
		first = testBuild()
		return first
	})
	if err != nil {
		t.Fatalf("Borrow() error = %v", err)
	}
	if got := evalCode(t, lease, "globalThis.kept = 1; 'made'"); got != "made" {
		t.Fatalf("eval = %q, want made", got)
	}
	release()

	second := testBuild()
	lease2, release2, err := m.Borrow(context.Background(), func() *CodemodeTool { return second })
	if err != nil {
		t.Fatalf("second Borrow() error = %v", err)
	}
	defer release2()
	if got := evalCode(t, lease2, "1 + 1"); got != "2" {
		t.Fatalf("second lease eval = %q, want 2", got)
	}
	if !first.closed.Load() {
		t.Error("first lease tool still open after release, want it closed")
	}
	if first.currentRuntime() != nil {
		t.Error("first lease tool still holds a runtime after release, want it dropped")
	}
}
