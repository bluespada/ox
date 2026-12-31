package agent

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

// TurnSetup is what one prompt needs from the caller's wiring: the selected
// model, its stream, and the codemode borrow hook for tools.
type TurnSetup struct {
	Model         protocol.Model
	System        string
	Effort        string
	ContextWindow int
	Stream        StreamFunc
	Borrow        func(ctx context.Context, out io.Writer) (ModelTool, func(), error)
	Cost          func(*protocol.Usage) *protocol.Cost
}

// ServiceOptions wires one agent service.
type ServiceOptions struct {
	ID       ID
	ParentID ID
	Setup    func() (TurnSetup, error)
	Emit     func(protocol.TurnEvent)
	// Sessions owns this agent's active session store. Nil keeps history in
	// memory only.
	Sessions *SessionManager
	// Now is the clock for the active turn snapshot and turn durations; nil
	// uses time.Now.
	Now func() time.Time
	// CompactDue reports whether the session should compact automatically
	// before the next queued prompt. Nil disables automatic compaction.
	CompactDue func() bool
	// CompactRun runs one compaction on the worker goroutine, first canceling
	// and finishing any running turn, and returns its result. reason is
	// ReasonManual or ReasonThreshold.
	CompactRun func(ctx context.Context, store *sessions.Store, reason, instructions string) (sessions.CompactionResult, error)
	// CompactionStatus reports the compaction currently in flight, if any, so
	// an attaching screen can restore its indicator.
	CompactionStatus func() (reason string, startedMs int64, ok bool)
}

// maxPending bounds the queued prompts behind the running turn.
const maxPending = 16

// Service owns one agent's conversation history and runs submitted prompts in
// order. Wiring supplies Setup and Emit; Service owns the turn loop.
type Service struct {
	opts          ServiceOptions
	ctx           context.Context
	cancel        context.CancelFunc
	compacts      chan *compactJob
	wake          chan struct{}
	queue         *Queue
	nextSeq       atomic.Uint64
	wg            sync.WaitGroup
	history       []protocol.Message
	turnStop      atomic.Pointer[context.CancelFunc]
	compactStop   atomic.Pointer[context.CancelFunc]
	activeTurn    atomic.Pointer[protocol.TurnStatus]
	contextWindow atomic.Int64
	compacting    atomic.Bool
	busy          atomic.Bool
	draining      atomic.Bool
	announced     atomic.Bool
	now           func() time.Time
	closeOne      sync.Once
}

// compactJob is a queued manual compaction; done receives its outcome.
type compactJob struct {
	ctx          context.Context
	instructions string
	done         chan compactOutcome
}

type compactOutcome struct {
	result sessions.CompactionResult
	err    error
}

// ErrServiceClosed means the agent service is shutting down.
var ErrServiceClosed = errors.New("agent: service closed")

// ErrCompactionUnavailable means the service has no compaction runner wired.
var ErrCompactionUnavailable = errors.New("agent: compaction unavailable")

// NewService starts a service worker on ctx.
func NewService(ctx context.Context, opts ServiceOptions) *Service {
	if ctx == nil {
		ctx = context.Background()
	}
	sctx, cancel := context.WithCancel(ctx)
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	s := &Service{
		opts:     opts,
		ctx:      sctx,
		cancel:   cancel,
		compacts: make(chan *compactJob, 1),
		wake:     make(chan struct{}, 1),
		queue:    NewQueue(QueueOneAtATime, maxPending, 0, 0),
		now:      now,
	}
	logScope.Infof("id=%s service start", opts.ID)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.worker()
	}()
	return s
}

// worker runs queued prompts and compactions strictly one at a time. A
// queued manual compaction goes first; otherwise, when a prompt waits and the
// policy says the session is due, an automatic compaction runs right before
// that prompt starts.
func (s *Service) worker() {
	for {
		if s.draining.Load() {
			return
		}
		select {
		case <-s.ctx.Done():
			return
		default:
		}
		select {
		case job := <-s.compacts:
			s.runCompact(job)
			continue
		default:
		}
		if s.queue.Len() > 0 && !s.draining.Load() {
			s.busy.Store(true)
			if s.opts.CompactDue != nil && s.opts.CompactDue() {
				s.runAutoCompact()
			}
			if text, ok := s.queue.Pop(); ok {
				if s.announced.Load() {
					s.emitQueueState()
				}
				s.runTurn(text)
				s.busy.Store(false)
				continue
			}
			s.busy.Store(false)
		}
		select {
		case <-s.ctx.Done():
			return
		case job := <-s.compacts:
			s.runCompact(job)
		case <-s.wake:
			if s.draining.Load() {
				return
			}
		}
	}
}

// runCompact runs one queued manual compaction on the worker goroutine. Any
// running turn was already canceled by CompactTurn, and because the worker
// runs jobs in order that turn has finished and committed before this runs.
func (s *Service) runCompact(job *compactJob) {
	defer s.compacting.Store(false)
	var store *sessions.Store
	if s.opts.Sessions != nil {
		store = s.opts.Sessions.Active()
	}
	if s.opts.CompactRun == nil {
		job.done <- compactOutcome{err: ErrCompactionUnavailable}
		return
	}
	result, err := s.opts.CompactRun(job.ctx, store, ReasonManual, job.instructions)
	job.done <- compactOutcome{result: result, err: err}
}

// runAutoCompact runs one automatic compaction on the worker goroutine between
// turns, so the compaction indicator and the next turn never overlap.
func (s *Service) runAutoCompact() {
	if !s.compacting.CompareAndSwap(false, true) {
		return
	}
	defer s.compacting.Store(false)
	if s.opts.CompactRun == nil {
		return
	}
	var store *sessions.Store
	if s.opts.Sessions != nil {
		store = s.opts.Sessions.Active()
	}
	if store == nil {
		return
	}
	runCtx, stop := context.WithCancel(s.ctx)
	s.compactStop.Store(&stop)
	defer func() {
		s.compactStop.Store(nil)
		stop()
	}()
	_, _ = s.opts.CompactRun(runCtx, store, ReasonThreshold, "")
}

// CompactTurn cancels any running turn and queues one manual compaction on
// the worker, so the cancellation finishes and commits before the compaction
// reads or writes the session store. It reports ErrCompactionRunning when a
// compaction is already queued or running, and ErrServiceClosed when the
// service is shutting down.
func (s *Service) CompactTurn(ctx context.Context, instructions string) (sessions.CompactionResult, error) {
	select {
	case <-s.ctx.Done():
		return sessions.CompactionResult{}, ErrServiceClosed
	default:
	}
	if !s.compacting.CompareAndSwap(false, true) {
		return sessions.CompactionResult{}, ErrCompactionRunning
	}
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, stop := context.WithCancel(ctx)
	s.compactStop.Store(&stop)
	defer func() {
		s.compactStop.Store(nil)
		stop()
	}()
	job := &compactJob{ctx: runCtx, instructions: instructions, done: make(chan compactOutcome, 1)}
	s.stopTurn()
	select {
	case s.compacts <- job:
	case <-s.ctx.Done():
		s.compacting.Store(false)
		return sessions.CompactionResult{}, ErrServiceClosed
	default:
		s.compacting.Store(false)
		return sessions.CompactionResult{}, ErrQueueFull
	}
	s.signal()
	select {
	case outcome := <-job.done:
		return outcome.result, outcome.err
	case <-ctx.Done():
		return sessions.CompactionResult{}, ctx.Err()
	case <-s.ctx.Done():
		return sessions.CompactionResult{}, ErrServiceClosed
	}
}

// Submit queues one prompt for the worker and returns its submission
// sequence. A prompt submitted while a turn runs joins the steering queue, so
// the running turn picks it up at its next request boundary; otherwise it
// starts a new turn. It does not block: a full queue or closed service
// returns an error so a caller can report the input was not accepted.
func (s *Service) Submit(text string) (uint64, error) {
	select {
	case <-s.ctx.Done():
		return 0, ErrServiceClosed
	default:
	}
	if err := s.queue.Enqueue(text); err != nil {
		return 0, err
	}
	seq := s.nextSeq.Add(1)
	if s.busy.Load() {
		s.emitQueueState()
	}
	s.signal()
	return seq, nil
}

func (s *Service) Pending() []string {
	return s.queue.Snapshot()
}

// DrainPending removes every queued prompt and returns them joined by a
// newline, in the order they were submitted. A drained queue is neither run
// nor reported as delivered.
func (s *Service) DrainPending() string {
	items := s.queue.Clear()
	if len(items) == 0 {
		return ""
	}
	s.emitQueueState()
	return strings.Join(items, "\n")
}

// CompactionStatus reports the compaction currently running, if any.
func (s *Service) CompactionStatus() (reason string, startedMs int64, ok bool) {
	if s.opts.CompactionStatus == nil {
		return "", 0, false
	}
	return s.opts.CompactionStatus()
}

func (s *Service) onDelivered(_, text string) {
	s.emit(&protocol.TurnEvent{Session: s.opts.ID.String(), Topic: protocol.TopicUserMessage, Text: text})
	s.emitQueueState()
}

// signal wakes the worker to look at the queue.
func (s *Service) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Cancel stops the running turn or the running compaction. The worker stays
// alive and the next queued prompt runs as a new turn; an idle service ignores
// it.
func (s *Service) Cancel() {
	s.stopTurn()
	if stop := s.compactStop.Load(); stop != nil {
		(*stop)()
	}
}

// stopTurn cancels only the running turn, so CompactTurn can clear the way for
// a queued compaction without cancelling a compaction that already holds the
// in-flight flag.
func (s *Service) stopTurn() {
	if stop := s.turnStop.Load(); stop != nil {
		(*stop)()
	}
}

// SetCompactDue attaches the automatic compaction check after the service is
// built, so the check can close over the session store and context.
func (s *Service) SetCompactDue(due func() bool) {
	s.opts.CompactDue = due
}

// SetCompactRunner attaches the worker-side compaction runner after the
// service is built, so the runner can close over the caller's compactor.
func (s *Service) SetCompactRunner(run func(ctx context.Context, store *sessions.Store, reason, instructions string) (sessions.CompactionResult, error)) {
	s.opts.CompactRun = run
}

// SetCompactionStatus attaches the running compaction snapshot after the
// service is built, so a Transcript call can restore the compaction indicator.
func (s *Service) SetCompactionStatus(fn func() (reason string, startedMs int64, ok bool)) {
	s.opts.CompactionStatus = fn
}

// ID returns the agent service's ID.
func (s *Service) ID() ID { return s.opts.ID }

// ParentID returns the parent agent's ID, or empty for a root agent.
func (s *Service) ParentID() ID { return s.opts.ParentID }

// Close lets the running turn finish and commit, then stops the worker and
// closes the session store. A turn in flight keeps its work; only queued
// prompts that never started are dropped.
func (s *Service) Close() {
	s.closeOne.Do(func() {
		logScope.Infof("id=%s service close", s.opts.ID)
		s.draining.Store(true)
		s.queue.Clear()
		s.signal()
		s.wg.Wait()
		s.cancel()
		if s.opts.Sessions != nil {
			s.opts.Sessions.Close()
		}
	})
}

// emitQueueState publishes the current queue snapshot on the agent channel,
// so every attached screen shows the same pending prompts.
func (s *Service) emitQueueState() {
	items := s.Pending()
	s.announced.Store(len(items) > 0)
	s.emit(&protocol.TurnEvent{
		Session: s.opts.ID.String(),
		Topic:   protocol.TopicQueueState,
		Queue:   &protocol.QueuePayload{Items: items},
	})
}

func (s *Service) emit(ev *protocol.TurnEvent) {
	current := s.activeTurn.Load()
	if next := nextTurnStatus(current, ev, s.now()); next != current {
		s.activeTurn.Store(next)
	}
	if s.opts.Emit != nil {
		s.opts.Emit(*ev)
	}
}

func (s *Service) runTurn(text string) {
	logScope.Infof("id=%s prompt chars=%d", s.opts.ID, len(text))
	turnCtx, stop := context.WithCancel(s.ctx)
	s.turnStop.Store(&stop)
	defer func() {
		s.turnStop.Store(nil)
		stop()
	}()
	s.emit(&protocol.TurnEvent{Session: s.opts.ID.String(), Topic: protocol.TopicTurnStart, Text: text})
	setup, err := s.opts.Setup()
	if err != nil {
		logScope.Errorf("id=%s setup failed: %v", s.opts.ID, err)
		s.emit(&protocol.TurnEvent{Session: s.opts.ID.String(), Topic: protocol.TopicTurnEnd, Error: err.Error()})
		return
	}
	var store *sessions.Store
	if s.opts.Sessions != nil {
		var err error
		store, err = s.opts.Sessions.Ensure()
		if err != nil {
			logScope.Errorf("id=%s session store: %v", s.opts.ID, err)
			s.emit(&protocol.TurnEvent{Session: s.opts.ID.String(), Topic: protocol.TopicTurnEnd, Error: err.Error()})
			return
		}
	}
	history := slices.Clone(s.history)
	if store != nil {
		history = store.Transcript()
	}
	messages := slices.Clone(history)
	messages = append(messages, protocol.Message{Role: protocol.RoleUser, Text: text})
	var sessionUsage protocol.Usage
	var sessionTurns int
	sessionCWD := ""
	if s.opts.Sessions != nil {
		sessionCWD = s.opts.Sessions.SessionCWD("")
	}
	if store != nil {
		totals := store.UsageTotals()
		sessionUsage = totals.Session
		sessionTurns = totals.Turns
		sessionCWD = store.CWD()
	}
	s.contextWindow.Store(int64(setup.ContextWindow))
	turn := Turn{
		SessionID: s.opts.ID,
		ParentID:  s.opts.ParentID,
		Request:   &protocol.Request{Model: setup.Model, System: setup.System, Messages: messages, Effort: setup.Effort},
		Stream:    setup.Stream,
		Emit:      func(ev protocol.TurnEvent) { s.emit(&ev) },
		Store:     store,
		UserText:  text,
		Hooks: Hooks{
			Steering:    s.queue,
			OnDelivered: s.onDelivered,
		},
		ContextWindow: setup.ContextWindow,
		Cost:          setup.Cost,
		Borrow:        setup.Borrow,
		Now:           s.now,
		SessionUsage:  sessionUsage,
		SessionTurns:  sessionTurns,
		SessionCWD:    sessionCWD,
	}
	steps, err := RunTurn(turnCtx, &turn, DiscardOutput{})
	if err != nil {
		logScope.Warnf("id=%s turn failed: %v", s.opts.ID, err)
		return
	}
	if store == nil {
		s.history = slices.Concat(messages, stepMessages(steps))
	}
	logScope.Infof("id=%s turn done steps=%d", s.opts.ID, len(steps))
}

func stepMessages(steps []Step) []protocol.Message {
	out := make([]protocol.Message, 0, len(steps))
	for i := range steps {
		out = append(out, steps[i].Message)
	}
	return out
}
