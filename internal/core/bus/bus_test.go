package bus

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func mustNew(t *testing.T, opts Options) *Bus {
	t.Helper()
	b, err := New(opts)
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	return b
}

func mustOn[T any](t *testing.T, b *Bus, key string, handler func(context.Context, T)) {
	t.Helper()
	if err := b.On[T](key, handler); err != nil {
		t.Fatalf("On error: %v", err)
	}
}

func mustEmit[T any](t *testing.T, b *Bus, key string, payload T) {
	t.Helper()
	if err := b.Emit[T](key, payload); err != nil {
		t.Fatalf("Emit error: %v", err)
	}
}

func mustShutdown(t *testing.T, b *Bus) {
	t.Helper()
	if err := b.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown error: %v", err)
	}
}

func TestShouldRejectNegativeCapacityWhenCreatingBus(t *testing.T) {
	if _, err := New(Options{Capacity: -1}); !errors.Is(err, ErrInvalidCapacity) {
		t.Errorf("New error = %v, want ErrInvalidCapacity", err)
	}
}

func TestShouldCreateBusWhenCapacityIsZero(t *testing.T) {
	b, err := New(Options{})
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	mustShutdown(t, b)
}

func TestShouldRejectEmptyKeyWhenRegisteringHandler(t *testing.T) {
	b := mustNew(t, Options{})
	defer mustShutdown(t, b)
	handler := func(context.Context, int) {}

	if err := b.On[int]("", handler); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("On error = %v, want ErrInvalidKey", err)
	}
}

func TestShouldRejectNilHandlerWhenRegisteringHandler(t *testing.T) {
	b := mustNew(t, Options{})
	defer mustShutdown(t, b)

	if err := b.On[int]("k", nil); !errors.Is(err, ErrNilHandler) {
		t.Errorf("On error = %v, want ErrNilHandler", err)
	}
}

func TestShouldRejectEmptyKeyWhenEmitting(t *testing.T) {
	b := mustNew(t, Options{})
	defer mustShutdown(t, b)

	if err := b.Emit[int]("", 1); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("Emit error = %v, want ErrInvalidKey", err)
	}
}

func TestShouldIgnoreEmitWhenKeyHasNoHandlers(t *testing.T) {
	b := mustNew(t, Options{})
	defer mustShutdown(t, b)

	if err := b.Emit[int]("missing", 1); err != nil {
		t.Errorf("Emit error = %v, want nil", err)
	}
}

func TestShouldRejectEmitWhenPayloadTypeDiffersFromKeyType(t *testing.T) {
	b := mustNew(t, Options{})
	defer mustShutdown(t, b)
	mustOn[int](t, b, "k", func(context.Context, int) {})

	if err := b.Emit[string]("k", "x"); !errors.Is(err, ErrTypeMismatch) {
		t.Errorf("Emit error = %v, want ErrTypeMismatch", err)
	}
}

func TestShouldRejectOnWhenHandlerTypeDiffersFromKeyType(t *testing.T) {
	b := mustNew(t, Options{})
	defer mustShutdown(t, b)
	mustOn[int](t, b, "k", func(context.Context, int) {})

	if err := b.On[string]("k", func(context.Context, string) {}); !errors.Is(err, ErrTypeMismatch) {
		t.Errorf("On error = %v, want ErrTypeMismatch", err)
	}
}

func TestShouldDeliverPayloadWhenHandlerRegistered(t *testing.T) {
	b := mustNew(t, Options{})
	defer mustShutdown(t, b)
	out := make(chan int, 1)
	mustOn[int](t, b, "number", func(_ context.Context, value int) { out <- value })

	mustEmit(t, b, "number", 42)
	if got := <-out; got != 42 {
		t.Errorf("handler value = %d, want 42", got)
	}
}

func TestShouldDeliverPayloadToEveryHandlerWhenBroadcast(t *testing.T) {
	b := mustNew(t, Options{})
	defer mustShutdown(t, b)
	first := make(chan int, 1)
	second := make(chan int, 1)
	mustOn[int](t, b, "k", func(_ context.Context, value int) { first <- value })
	mustOn[int](t, b, "k", func(_ context.Context, value int) { second <- value })

	mustEmit(t, b, "k", 7)
	if got := <-first; got != 7 {
		t.Errorf("first handler value = %d, want 7", got)
	}
	if got := <-second; got != 7 {
		t.Errorf("second handler value = %d, want 7", got)
	}
}

func TestShouldIsolateKeysWhenHandlersRegisteredForDifferentKeys(t *testing.T) {
	b := mustNew(t, Options{})
	defer mustShutdown(t, b)
	left := make(chan int, 1)
	right := make(chan int, 1)
	mustOn[int](t, b, "left", func(_ context.Context, value int) { left <- value })
	mustOn[int](t, b, "right", func(_ context.Context, value int) { right <- value })

	mustEmit(t, b, "left", 9)
	if got := <-left; got != 9 {
		t.Errorf("left handler value = %d, want 9", got)
	}
	select {
	case got := <-right:
		t.Errorf("right handler received %d, want nothing", got)
	default:
	}
}

func TestShouldDropEmitWhenHandlerQueueIsFull(t *testing.T) {
	b := mustNew(t, Options{Capacity: 1})
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	received := make(chan int, 2)
	mustOn[int](t, b, "k", func(_ context.Context, value int) {
		started <- struct{}{}
		<-release
		received <- value
	})

	mustEmit(t, b, "k", 1)
	<-started
	mustEmit(t, b, "k", 2)
	mustEmit(t, b, "k", 3)

	if got := b.Dropped(); got != 1 {
		t.Errorf("Dropped = %d, want 1", got)
	}
	close(release)
	if got := <-received; got != 1 {
		t.Errorf("first received = %d, want 1", got)
	}
	if got := <-received; got != 2 {
		t.Errorf("second received = %d, want 2", got)
	}
	mustShutdown(t, b)
}

func TestShouldNotAllocateWhenEmitting(t *testing.T) {
	b := mustNew(t, Options{Capacity: 1024})
	var count atomic.Int64
	mustOn[int](t, b, "k", func(context.Context, int) { count.Add(1) })
	var emitErr error

	allocs := testing.AllocsPerRun(1000, func() {
		emitErr = b.Emit[int]("k", 1)
	})
	if emitErr != nil {
		t.Fatalf("Emit error: %v", emitErr)
	}
	if allocs != 0 {
		t.Errorf("allocs per Emit = %v, want 0", allocs)
	}
	mustShutdown(t, b)
}

func TestShouldRejectEmitWhenBusIsShutDown(t *testing.T) {
	b := mustNew(t, Options{})
	mustShutdown(t, b)

	if err := b.Emit[int]("k", 1); !errors.Is(err, ErrClosed) {
		t.Errorf("Emit error = %v, want ErrClosed", err)
	}
}

func TestShouldRejectOnWhenBusIsShutDown(t *testing.T) {
	b := mustNew(t, Options{})
	mustShutdown(t, b)

	err := b.On[int]("k", func(context.Context, int) {})
	if !errors.Is(err, ErrClosed) {
		t.Errorf("On error = %v, want ErrClosed", err)
	}
}

func TestShouldWaitForHandlerCleanupWhenShutdown(t *testing.T) {
	b := mustNew(t, Options{})
	started := make(chan struct{}, 1)
	cleaned := make(chan struct{})
	mustOn[int](t, b, "k", func(ctx context.Context, _ int) {
		started <- struct{}{}
		<-ctx.Done()
		close(cleaned)
	})

	mustEmit(t, b, "k", 1)
	<-started
	if err := b.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown error: %v", err)
	}
	select {
	case <-cleaned:
	default:
		t.Error("Shutdown returned before handler cleanup finished")
	}
}

func TestShouldReturnContextErrorWhenHandlerOutlivesShutdownContext(t *testing.T) {
	b := mustNew(t, Options{})
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	mustOn[int](t, b, "k", func(context.Context, int) {
		started <- struct{}{}
		<-release
	})
	mustEmit(t, b, "k", 1)
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := b.Shutdown(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Shutdown error = %v, want context.Canceled", err)
	}
	close(release)
	mustShutdown(t, b)
}

func TestShouldReturnNilWhenShutdownCalledTwice(t *testing.T) {
	b := mustNew(t, Options{})
	mustOn[int](t, b, "k", func(context.Context, int) {})
	mustShutdown(t, b)

	if err := b.Shutdown(context.Background()); err != nil {
		t.Errorf("second Shutdown error = %v, want nil", err)
	}
}
