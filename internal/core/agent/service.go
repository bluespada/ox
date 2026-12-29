package agent

import (
	"context"
	"errors"
	"io"
	"slices"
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
	// Compact hooks a pre-turn compaction check: when it reports due, the
	// service compacts the session before building the request. Nil disables
	// automatic compaction.
	Compact func(ctx context.Context, store *sessions.Store)
	// CompactRun runs one manual compaction on the worker goroutine, first
	// canceling and finishing any running turn, and returns its result.
	CompactRun func(ctx context.Context, store *sessions.Store, instructions string) (sessions.CompactionResult, error)
	// EmitCompaction publishes one compaction lifecycle event on the agent
	// channel. Nil drops compaction events.
	EmitCompaction func(topic protocol.Topic, payload protocol.CompactionPayload)
}

// Service owns one agent's conversation history and runs submitted prompts in
// order. Wiring supplies Setup and Emit; Service owns the turn loop.
type Service struct {
	opts          ServiceOptions
	ctx           context.Context
	cancel        context.CancelFunc
	jobs          chan serviceJob
	nextSeq       atomic.Uint64
	wg            sync.WaitGroup
	history       []protocol.Message
	turnStop      atomic.Pointer[context.CancelFunc]
	activeTurn    atomic.Pointer[protocol.TurnStatus]
	contextWindow atomic.Int64
	compacting    atomic.Bool
	now           func() time.Time
	closeOne      sync.Once
}

// serviceJob is one unit of work for the worker goroutine: a prompt turn or a
// manual compaction. The worker runs them strictly in order, so a compaction
// always starts after the turn it canceled has committed.
type serviceJob struct {
	text    string
	compact *compactJob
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
	s := &Service{opts: opts, ctx: sctx, cancel: cancel, jobs: make(chan serviceJob, 16), now: now}
	logScope.Infof("id=%s service start", opts.ID)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			select {
			case job := <-s.jobs:
				s.runJob(job)
			case <-sctx.Done():
				return
			}
		}
	}()
	return s
}

// runJob runs one queued unit of work on the worker goroutine.
func (s *Service) runJob(job serviceJob) {
	if job.compact != nil {
		s.runCompact(job.compact)
		return
	}
	s.runTurn(job.text)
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
	result, err := s.opts.CompactRun(job.ctx, store, job.instructions)
	job.done <- compactOutcome{result: result, err: err}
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
	job := &compactJob{ctx: ctx, instructions: instructions, done: make(chan compactOutcome, 1)}
	s.Cancel()
	select {
	case s.jobs <- serviceJob{compact: job}:
	case <-s.ctx.Done():
		s.compacting.Store(false)
		return sessions.CompactionResult{}, ErrServiceClosed
	default:
		s.compacting.Store(false)
		return sessions.CompactionResult{}, ErrQueueFull
	}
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
// sequence. It does not block: a full queue or closed service returns an
// error so a caller can report the input was not accepted.
func (s *Service) Submit(text string) (uint64, error) {
	select {
	case <-s.ctx.Done():
		return 0, ErrServiceClosed
	default:
	}
	seq := s.nextSeq.Add(1)
	select {
	case s.jobs <- serviceJob{text: text}:
		return seq, nil
	case <-s.ctx.Done():
		return 0, ErrServiceClosed
	default:
		return 0, ErrQueueFull
	}
}

// Cancel stops the running turn. The worker stays alive and the next queued
// prompt runs as a new turn; an idle service ignores it.
func (s *Service) Cancel() {
	if stop := s.turnStop.Load(); stop != nil {
		(*stop)()
	}
}

// SetCompactHook attaches the pre-turn compaction check after the service is
// built, so the hook can close over the caller that owns the service.
func (s *Service) SetCompactHook(hook func(ctx context.Context, store *sessions.Store)) {
	s.opts.Compact = hook
}

// SetCompactRunner attaches the worker-side manual compaction runner after the
// service is built, so the runner can close over the caller's compactor.
func (s *Service) SetCompactRunner(run func(ctx context.Context, store *sessions.Store, instructions string) (sessions.CompactionResult, error)) {
	s.opts.CompactRun = run
}

// ID returns the agent service's ID.
func (s *Service) ID() ID { return s.opts.ID }

// ParentID returns the parent agent's ID, or empty for a root agent.
func (s *Service) ParentID() ID { return s.opts.ParentID }

// Close stops the worker and waits for the current turn to finish.
func (s *Service) Close() {
	s.closeOne.Do(func() {
		logScope.Infof("id=%s service close", s.opts.ID)
		s.cancel()
		s.wg.Wait()
		if s.opts.Sessions != nil {
			s.opts.Sessions.Close()
		}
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
	if s.opts.Compact != nil && store != nil {
		s.opts.Compact(turnCtx, store)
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
		SessionID:     s.opts.ID,
		ParentID:      s.opts.ParentID,
		Request:       &protocol.Request{Model: setup.Model, System: setup.System, Messages: messages, Effort: setup.Effort},
		Stream:        setup.Stream,
		Emit:          func(ev protocol.TurnEvent) { s.emit(&ev) },
		Store:         store,
		UserText:      text,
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
