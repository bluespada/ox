package runtime

import (
	"context"
	"errors"
	"sync/atomic"
)

// ErrSlotsClosed reports a borrow or eval on a closed slot manager.
var ErrSlotsClosed = errors.New("runtime: slot manager closed")

// Lease is one borrowed slot for the duration of a turn. The slot goroutine
// builds the turn's CodemodeTool, serves every Eval on it (so globalThis JS
// state persists across that turn's codemode calls), and closes it when the
// lease is released. The borrower never touches the tool directly, so it stays
// pinned to the slot goroutine for its whole life.
type Lease struct {
	slot *Slot
}

// Eval runs work with the turn's CodemodeTool on the slot goroutine.
func (l *Lease) Eval(ctx context.Context, work func(*CodemodeTool) error) error {
	reply := make(chan error, 1)
	select {
	case l.slot.evals <- evalRequest{work: work, reply: reply}:
	case <-l.slot.done:
		return ErrSlotsClosed
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

type evalRequest struct {
	work  func(*CodemodeTool) error
	reply chan error
}

// Slot is one QuickJS slot: one goroutine that owns the tool of the lease it
// is serving. A slot never moves between goroutines.
type Slot struct {
	lease    chan chan *CodemodeTool
	evals    chan evalRequest
	releases chan struct{}
	closed   chan struct{}
	done     chan struct{}
}

func (s *Slot) serve() {
	defer close(s.done)
	for {
		var tool *CodemodeTool
		select {
		case <-s.closed:
			return
		case reply := <-s.lease:
			tool = <-reply
		}
		if tool == nil {
			continue
		}
		for {
			select {
			case <-s.closed:
				tool.Close()
				return
			case <-s.releases:
				tool.Close()
				goto next
			case req := <-s.evals:
				var err error
				if req.work != nil {
					err = req.work(tool)
				}
				req.reply <- err
			}
		}
	next:
	}
}

// Manager owns a fixed number of QuickJS slots.
type Manager struct {
	slots  []*Slot
	free   chan *Slot
	closed chan struct{}
	once   atomic.Bool
}

// NewManager builds a manager that owns size slots (default DefaultWorkers).
func NewManager(size int) *Manager {
	if size <= 0 {
		size = DefaultWorkers()
	}
	logScope.Infof("init slot manager size=%d", size)
	m := &Manager{slots: make([]*Slot, 0, size), free: make(chan *Slot, size), closed: make(chan struct{})}
	for range size {
		slot := &Slot{
			lease:    make(chan chan *CodemodeTool),
			evals:    make(chan evalRequest),
			releases: make(chan struct{}),
			closed:   make(chan struct{}),
			done:     make(chan struct{}),
		}
		m.slots = append(m.slots, slot)
		m.free <- slot
		go slot.serve()
	}
	return m
}

// Borrow claims one slot for a turn. build, when non-nil, runs on the slot
// goroutine and the tool it returns serves every Eval on the lease. release
// closes the turn's tool on the slot goroutine and returns the slot for
// reuse; it is safe to call more than once.
func (m *Manager) Borrow(ctx context.Context, build func() *CodemodeTool) (*Lease, func(), error) {
	var slot *Slot
	select {
	case slot = <-m.free:
	case <-m.closed:
		logScope.Warnf("borrow refused: slots closed")
		return nil, nil, ErrSlotsClosed
	case <-ctx.Done():
		logScope.Warnf("borrow canceled: %v", ctx.Err())
		return nil, nil, ctx.Err()
	}
	ready := make(chan *CodemodeTool, 1)
	ready <- build()
	select {
	case <-m.closed:
		return nil, nil, ErrSlotsClosed
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case slot.lease <- ready:
	}
	var once atomic.Bool
	logScope.Debugf("borrow slot")
	release := func() {
		if !once.CompareAndSwap(false, true) {
			return
		}
		select {
		case slot.releases <- struct{}{}:
		case <-slot.done:
		}
		m.free <- slot
		logScope.Debugf("release slot")
	}
	return &Lease{slot: slot}, release, nil
}

// Close closes every slot and waits for its goroutine to exit.
func (m *Manager) Close(ctx context.Context) error {
	if m.once.CompareAndSwap(false, true) {
		close(m.closed)
		for _, slot := range m.slots {
			close(slot.closed)
		}
		logScope.Infof("close slot manager slots=%d", len(m.slots))
	}
	done := make(chan struct{})
	go func() {
		for _, slot := range m.slots {
			<-slot.done
		}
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

// Size reports how many slots the manager owns.
func (m *Manager) Size() int { return len(m.slots) }
