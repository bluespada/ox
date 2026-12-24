// Package workpool runs blocking jobs on a fixed set of workers. Short jobs
// and blocking jobs are separate classes: a blocking job may use at most
// workerCount-reserve workers at once, so reserve workers always stay free
// for short jobs.
package workpool

import (
	"context"
	"errors"
	"runtime"
	"sync"
)

// ErrClosed reports a submit after the pool started closing.
var ErrClosed = errors.New("workpool: closed")

// DefaultReserve is the number of workers kept free for short jobs.
const DefaultReserve = 2

// Class is the priority class of a job.
type Class uint8

const (
	// ClassShort is short work that must never wait behind blocking work.
	ClassShort Class = iota
	// ClassBlocking is long work such as a shell call.
	ClassBlocking
)

type job struct {
	ctx   context.Context
	fn    func(context.Context) error
	class Class
}

// Pool is a bounded worker set with work stealing. Short and blocking jobs
// live in separate queues; a worker always prefers short work, and blocking
// jobs are limited by a token count of workerCount-reserve.
type Pool struct {
	mu      sync.Mutex
	cond    *sync.Cond
	workers []*workerQueue
	next    int
	closed  bool
	tokens  chan struct{}
	reserve int
	wg      sync.WaitGroup
}

type workerQueue struct {
	short    []job
	blocking []job
}

// Options sizes the pool. Zero fields take defaults: Size defaults to
// 2*GOMAXPROCS, Reserve to DefaultReserve.
type Options struct {
	Size    int
	Reserve int
}

// New starts a pool with the given options.
func New(opts Options) *Pool {
	size := opts.Size
	if size <= 0 {
		size = 2 * runtime.GOMAXPROCS(0)
	}
	if size < 1 {
		size = 1
	}
	reserve := opts.Reserve
	if reserve == 0 {
		reserve = DefaultReserve
	}
	if reserve >= size {
		reserve = size - 1
	}
	if reserve < 0 {
		reserve = 0
	}
	p := &Pool{
		workers: make([]*workerQueue, size),
		tokens:  make(chan struct{}, size-reserve),
		reserve: reserve,
	}
	for i := range p.workers {
		p.workers[i] = &workerQueue{}
	}
	p.cond = sync.NewCond(&p.mu)
	p.wg.Add(size)
	for i := range p.workers {
		go p.run(i)
	}
	return p
}

// Reserve reports how many workers stay free for short jobs.
func (p *Pool) Reserve() int { return p.reserve }

// Size reports the worker count.
func (p *Pool) Size() int { return len(p.workers) }

// Submit queues a short job. A nil fn is ignored.
func (p *Pool) Submit(ctx context.Context, fn func(context.Context) error) error {
	return p.submit(ctx, fn, ClassShort)
}

// SubmitBlocking queues a long job. It waits for a blocking token when the
// blocking class is saturated, and honors ctx while waiting.
func (p *Pool) SubmitBlocking(ctx context.Context, fn func(context.Context) error) error {
	return p.submit(ctx, fn, ClassBlocking)
}

func (p *Pool) submit(ctx context.Context, fn func(context.Context) error, class Class) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if fn == nil {
		return nil
	}
	if p.closed {
		return ErrClosed
	}
	if class == ClassBlocking {
		select {
		case p.tokens <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		if class == ClassBlocking {
			<-p.tokens
		}
		return ErrClosed
	}
	slot := p.next
	p.next = (p.next + 1) % len(p.workers)
	p.workers[slot].enqueue(job{ctx: ctx, fn: fn, class: class})
	p.cond.Broadcast()
	p.mu.Unlock()
	return nil
}

func (q *workerQueue) enqueue(j job) {
	if j.class == ClassBlocking {
		q.blocking = append(q.blocking, j)
		return
	}
	q.short = append(q.short, j)
}

// takeFirst removes the oldest job of a class.
func (q *workerQueue) takeFirst(class Class) (job, bool) {
	var list *[]job
	if class == ClassBlocking {
		list = &q.blocking
	} else {
		list = &q.short
	}
	if len(*list) == 0 {
		return job{}, false
	}
	j := (*list)[0]
	*list = (*list)[1:]
	return j, true
}

// stealHalf moves half of the worker's short jobs, else half of its blocking
// jobs, into dst and reports the first stolen job.
func (q *workerQueue) stealHalf(dst *workerQueue) (job, bool) {
	for _, class := range []Class{ClassShort, ClassBlocking} {
		list := &q.short
		if class == ClassBlocking {
			list = &q.blocking
		}
		n := len(*list) / 2
		if n == 0 {
			n = len(*list)
		}
		if n == 0 {
			continue
		}
		taken := append([]job(nil), (*list)[:n]...)
		*list = (*list)[n:]
		for _, j := range taken[1:] {
			dst.enqueue(j)
		}
		return taken[0], true
	}
	return job{}, false
}

func (p *Pool) popShort(index int) (job, bool) {
	if j, ok := p.workers[index].takeFirst(ClassShort); ok {
		return j, true
	}
	n := len(p.workers)
	for i := 1; i < n; i++ {
		other := p.workers[(index+i)%n]
		if j, ok := other.stealHalf(p.workers[index]); ok {
			return j, true
		}
	}
	return job{}, false
}

func (p *Pool) popBlocking(index int) (job, bool) {
	if j, ok := p.workers[index].takeFirst(ClassBlocking); ok {
		return j, true
	}
	n := len(p.workers)
	for i := 1; i < n; i++ {
		other := p.workers[(index+i)%n]
		if j, ok := other.takeFirst(ClassBlocking); ok {
			return j, true
		}
	}
	return job{}, false
}

func (p *Pool) run(index int) {
	defer p.wg.Done()
	for {
		p.mu.Lock()
		j, ok := p.popShort(index)
		if !ok {
			j, ok = p.popBlocking(index)
		}
		for !ok {
			if p.closed && p.empty() {
				p.mu.Unlock()
				return
			}
			p.cond.Wait()
			j, ok = p.popShort(index)
			if !ok {
				j, ok = p.popBlocking(index)
			}
		}
		p.mu.Unlock()
		_ = j.fn(j.ctx)
		if j.class == ClassBlocking {
			<-p.tokens
		}
		p.cond.Broadcast()
	}
}

func (p *Pool) empty() bool {
	for _, w := range p.workers {
		if len(w.short) > 0 || len(w.blocking) > 0 {
			return false
		}
	}
	return true
}

// Close stops accepting jobs, drains queued jobs, and waits for every worker
// to exit. The context bounds the wait.
func (p *Pool) Close(ctx context.Context) error {
	p.mu.Lock()
	p.closed = true
	p.cond.Broadcast()
	p.mu.Unlock()
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
