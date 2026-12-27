package runtime

import (
	"context"
	"errors"
	goruntime "runtime"
	"sync"

	"github.com/bluespada/ox/internal/logger"
)

var poolLog = logger.NewScope("runtime/pool")

// ErrPoolClosed reports a submit after the pool started closing.
var ErrPoolClosed = errors.New("runtime: pool closed")

// DefaultReserve is the number of workers kept free for short jobs.
const DefaultReserve = 2

// DefaultWorkers reports the adaptive default for the worker pool and the
// QuickJS slots: half of the available CPUs, floored to an int, at least 1.
func DefaultWorkers() int { return defaultWorkers(goruntime.GOMAXPROCS(0)) }

func defaultWorkers(cpus int) int { return max(1, cpus/2) }

// Class is the priority class of a pool job.
type Class uint8

const (
	// ClassShort is short work that must never wait behind blocking work.
	ClassShort Class = iota
	// ClassBlocking is long work such as a shell call.
	ClassBlocking
)

// PoolTask is the work a PoolJob runs on a worker. A pointer task lets a
// caller submit without allocating a closure.
type PoolTask interface {
	Run(ctx context.Context) error
}

// PoolJob is one blocking job the pool runs. The caller owns the job and its
// task, so Submit allocates neither a job nor a closure. A nil job or nil Task
// is ignored. Done, when non-nil, receives one value after Run returns and
// must be buffered so the worker never blocks.
type PoolJob struct {
	Ctx   context.Context
	Task  PoolTask
	Done  chan struct{}
	class Class
}

// Pool is a bounded worker set with work stealing. Short and blocking jobs
// live in separate queues; a worker always prefers short work, and blocking
// jobs are limited by a token count of Size-Reserve.
type Pool struct {
	mu      sync.Mutex
	cond    *sync.Cond
	workers []*poolWorkerQueue
	next    int
	closed  bool
	tokens  chan struct{}
	reserve int
	wg      sync.WaitGroup
}

type poolWorkerQueue struct {
	short    jobRing
	blocking jobRing
}

// jobRing is a growable FIFO ring. It keeps its backing array once grown, so
// a steady queue does not allocate on push or pop.
type jobRing struct {
	buf  []PoolJob
	head int
	n    int
}

func (r *jobRing) len() int { return r.n }

func (r *jobRing) push(j PoolJob) {
	if r.n == len(r.buf) {
		next := make([]PoolJob, max(4, len(r.buf)*2))
		for i := range r.n {
			next[i] = r.buf[(r.head+i)%len(r.buf)]
		}
		r.buf = next
		r.head = 0
	}
	r.buf[(r.head+r.n)%len(r.buf)] = j
	r.n++
}

func (r *jobRing) pop() (PoolJob, bool) {
	if r.n == 0 {
		return PoolJob{}, false
	}
	j := r.buf[r.head]
	r.buf[r.head] = PoolJob{}
	r.head = (r.head + 1) % len(r.buf)
	r.n--
	return j, true
}

// stealHalf moves half of r's jobs into dst and reports the first.
func (r *jobRing) stealHalf(dst *jobRing) (PoolJob, bool) {
	n := r.n / 2
	if n == 0 {
		n = r.n
	}
	if n == 0 {
		return PoolJob{}, false
	}
	first, _ := r.pop()
	for range n - 1 {
		j, _ := r.pop()
		dst.push(j)
	}
	return first, true
}

// PoolOptions sizes a Pool. Zero fields take defaults: Size defaults to
// DefaultWorkers (half of GOMAXPROCS floored), Reserve to DefaultReserve.
type PoolOptions struct {
	Size    int
	Reserve int
}

// NewPool starts a pool with the given options.
func NewPool(opts PoolOptions) *Pool {
	size := opts.Size
	if size <= 0 {
		size = DefaultWorkers()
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
		workers: make([]*poolWorkerQueue, size),
		tokens:  make(chan struct{}, size-reserve),
		reserve: reserve,
	}
	for i := range p.workers {
		p.workers[i] = &poolWorkerQueue{}
	}
	p.cond = sync.NewCond(&p.mu)
	p.wg.Add(size)
	for i := range p.workers {
		go p.run(i)
	}
	poolLog.Infof("init workers=%d reserve=%d", size, reserve)
	return p
}

// Reserve reports how many workers stay free for short jobs.
func (p *Pool) Reserve() int { return p.reserve }

// Size reports the worker count.
func (p *Pool) Size() int { return len(p.workers) }

// Submit queues a short job. A nil job or nil Task is ignored.
func (p *Pool) Submit(ctx context.Context, j *PoolJob) error {
	return p.submit(ctx, j, ClassShort)
}

// SubmitBlocking queues a long job. It waits for a blocking token when the
// blocking class is saturated, and honors ctx while waiting.
func (p *Pool) SubmitBlocking(ctx context.Context, j *PoolJob) error {
	return p.submit(ctx, j, ClassBlocking)
}

func (p *Pool) submit(ctx context.Context, j *PoolJob, class Class) error {
	if j == nil || j.Task == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if j.Ctx == nil {
		j.Ctx = ctx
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
		return ErrPoolClosed
	}
	j.class = class
	slot := p.next
	p.next = (p.next + 1) % len(p.workers)
	if class == ClassBlocking {
		p.workers[slot].blocking.push(*j)
	} else {
		p.workers[slot].short.push(*j)
	}
	p.cond.Broadcast()
	p.mu.Unlock()
	return nil
}

func (p *Pool) popShort(index int) (PoolJob, bool) {
	if j, ok := p.workers[index].short.pop(); ok {
		return j, true
	}
	n := len(p.workers)
	for i := 1; i < n; i++ {
		other := p.workers[(index+i)%n]
		if j, ok := other.short.stealHalf(&p.workers[index].short); ok {
			return j, true
		}
		if j, ok := other.blocking.stealHalf(&p.workers[index].blocking); ok {
			return j, true
		}
	}
	return PoolJob{}, false
}

func (p *Pool) popBlocking(index int) (PoolJob, bool) {
	if j, ok := p.workers[index].blocking.pop(); ok {
		return j, true
	}
	n := len(p.workers)
	for i := 1; i < n; i++ {
		other := p.workers[(index+i)%n]
		if j, ok := other.blocking.pop(); ok {
			return j, true
		}
	}
	return PoolJob{}, false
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
		_ = j.Task.Run(j.Ctx)
		if j.Done != nil {
			select {
			case j.Done <- struct{}{}:
			default:
			}
		}
		if j.class == ClassBlocking {
			<-p.tokens
		}
		p.cond.Broadcast()
	}
}

func (p *Pool) empty() bool {
	for _, w := range p.workers {
		if w.short.len() > 0 || w.blocking.len() > 0 {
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
		poolLog.Infof("close workers=%d", len(p.workers))
		return nil
	case <-ctx.Done():
		poolLog.Warnf("close timeout: %v", ctx.Err())
		return ctx.Err()
	}
}
