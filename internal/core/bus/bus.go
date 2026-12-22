package bus

import (
	"context"
	"sync"
	"sync/atomic"
)

const cacheLine = 64

const defaultCapacity = 256

// Options configures a Bus. Capacity is the buffered queue size per handler;
// zero uses defaultCapacity and negative values are rejected.
type Options struct {
	Capacity int
}

type paddedUint64 struct {
	v atomic.Uint64
	_ [cacheLine - 8]byte
}

type paddedBool struct {
	v atomic.Bool
	_ [cacheLine - 1]byte
}

type registry map[string]any

type topic[T any] struct {
	handlers []*subscription[T]
}

type subscription[T any] struct {
	_       [cacheLine]byte
	ch      chan T
	handler func(context.Context, T)
	cancel  context.CancelFunc
	removed chan struct{}
	_       [cacheLine]byte
}

// Bus is a keyed fan-out event bus with typed handlers. Emit never waits:
// a full handler queue drops and increments Dropped. Shutdown cancels handler
// contexts and waits for handlers to clean up until its context ends.
type Bus struct {
	opts   Options
	reg    atomic.Pointer[registry]
	closed paddedBool
	ctx    context.Context
	cancel context.CancelFunc

	mu           sync.Mutex
	wg           sync.WaitGroup
	shutdownOnce sync.Once
	stopped      chan struct{}

	dropped paddedUint64
}

func New(opts Options) (*Bus, error) {
	if opts.Capacity < 0 {
		return nil, ErrInvalidCapacity
	}
	if opts.Capacity == 0 {
		opts.Capacity = defaultCapacity
	}
	ctx, cancel := context.WithCancel(context.Background())
	empty := registry{}
	b := &Bus{
		opts:    opts,
		ctx:     ctx,
		cancel:  cancel,
		stopped: make(chan struct{}),
	}
	b.reg.Store(&empty)
	return b, nil
}

// On registers handler for key with payload type T. Multiple handlers may
// share a key; all receive each emitted payload. The handler context is
// canceled by Shutdown. The handler stays registered until Shutdown; callers
// that outlive one subscription use Subscribe and call its remove function.
func (b *Bus) On[T any](key string, handler func(context.Context, T)) error {
	_, err := b.Subscribe(key, handler)
	return err
}

// Subscribe registers handler like On and returns a remove function that
// unregisters the handler and waits for its goroutine to exit. remove is
// idempotent and safe to call after Shutdown.
func (b *Bus) Subscribe[T any](key string, handler func(context.Context, T)) (remove func(), err error) {
	if b == nil {
		return nil, ErrClosed
	}
	if key == "" {
		return nil, ErrInvalidKey
	}
	if handler == nil {
		return nil, ErrNilHandler
	}
	if b.closed.v.Load() {
		return nil, ErrClosed
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed.v.Load() {
		return nil, ErrClosed
	}

	current := *b.reg.Load()
	next := make(registry, len(current)+1)
	for k, v := range current {
		next[k] = v
	}

	var handlers []*subscription[T]
	if existing, ok := current[key]; ok {
		t, ok := existing.(*topic[T])
		if !ok {
			return nil, ErrTypeMismatch
		}
		handlers = append(handlers, t.handlers...)
	}
	subCtx, subCancel := context.WithCancel(b.ctx)
	sub := &subscription[T]{ch: make(chan T, b.opts.Capacity), handler: handler, cancel: subCancel, removed: make(chan struct{})}
	handlers = append(handlers, sub)
	next[key] = &topic[T]{handlers: handlers}
	b.reg.Store(&next)

	b.wg.Add(1)
	go run(subCtx, sub, &b.wg)

	var once sync.Once
	remove = func() {
		once.Do(func() {
			subCancel()
			<-sub.removed
			b.remove(key, sub)
		})
	}
	return remove, nil
}

func (b *Bus) remove[T any](key string, target *subscription[T]) {
	b.mu.Lock()
	defer b.mu.Unlock()
	current := *b.reg.Load()
	t, ok := current[key].(*topic[T])
	if !ok {
		return
	}
	kept := make([]*subscription[T], 0, len(t.handlers))
	for _, sub := range t.handlers {
		if sub != target {
			kept = append(kept, sub)
		}
	}
	next := make(registry, len(current))
	for k, v := range current {
		next[k] = v
	}
	if len(kept) == 0 {
		delete(next, key)
	} else {
		next[key] = &topic[T]{handlers: kept}
	}
	b.reg.Store(&next)
}

func run[T any](ctx context.Context, sub *subscription[T], wg *sync.WaitGroup) {
	defer wg.Done()
	defer close(sub.removed)
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		select {
		case <-ctx.Done():
			return
		case payload := <-sub.ch:
			sub.handler(ctx, payload)
		}
	}
}

// Emit fans payload out to every handler registered for key without waiting;
// a full queue drops that delivery. It returns ErrClosed, ErrInvalidKey, or
// ErrTypeMismatch when the key has a different payload type.
func (b *Bus) Emit[T any](key string, payload T) error {
	if b == nil {
		return ErrClosed
	}
	if key == "" {
		return ErrInvalidKey
	}
	if b.closed.v.Load() {
		return ErrClosed
	}
	entry, ok := (*b.reg.Load())[key]
	if !ok {
		return nil
	}
	t, ok := entry.(*topic[T])
	if !ok {
		return ErrTypeMismatch
	}
	for _, sub := range t.handlers {
		select {
		case sub.ch <- payload:
		default:
			b.dropped.v.Add(1)
		}
	}
	return nil
}

// Dropped reports how many handler deliveries were dropped because the
// handler queue was full.
func (b *Bus) Dropped() uint64 {
	if b == nil {
		return 0
	}
	return b.dropped.v.Load()
}

// Shutdown stops new On and Emit calls, cancels every handler context, and
// waits for handlers to return. It returns ctx.Err() if handlers outlive ctx;
// they keep running until they observe cancellation.
func (b *Bus) Shutdown(ctx context.Context) error {
	if b == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	b.shutdownOnce.Do(func() {
		b.mu.Lock()
		b.closed.v.Store(true)
		b.cancel()
		b.mu.Unlock()
		go func() {
			b.wg.Wait()
			close(b.stopped)
		}()
	})
	select {
	case <-b.stopped:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
