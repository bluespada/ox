package agent

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

var (
	// ErrCompactionRunning reports a compaction requested while one runs.
	ErrCompactionRunning = errors.New("compaction: another compaction is running")
	// ErrNoActiveSession reports a compaction before a session exists.
	ErrNoActiveSession = errors.New("compaction: no active session")
)

// CompactionConfig is the compaction policy the agent applies: whether
// automatic compaction runs, the trigger share, the recent-token keep, and
// the optional model and effort the summarizer uses instead of the session's.
type CompactionConfig struct {
	Enabled          bool
	TriggerPercent   int
	KeepRecentTokens int
	Model            string
	Effort           string
}

// CompactionHooks supply what the guard needs from the app: the active store,
// the summarizer's stream, and the selected model's window and output cap.
type CompactionHooks struct {
	Active     func() *sessions.Store
	Summarizer func(cfg CompactionConfig) (sessions.Summarizer, error)
	// Window returns the selected model's context window and output cap.
	Window func() (maxContext, maxOutput int)
	// Emit publishes a compaction lifecycle event by name.
	Emit func(name string, payload *CompactionEvent)
	// Now is the clock for the running status snapshot; nil uses time.Now.
	Now func() time.Time
}

// CompactionEvent carries one compaction lifecycle payload.
type CompactionEvent struct {
	Cycle        uint64
	Seq          uint64
	Type         string
	Reason       string
	TokensBefore int
	TokensAfter  int
	Summary      string
	DropRows     int
	Error        string
	Usage        *protocol.Usage
	Aborted      bool
}

// Compaction lifecycle event names.
const (
	CompactionStart  = "app.session_compact_start"
	CompactionResult = "app.session_compact_result"
	CompactionErr    = "app.session_compact_error"
	CompactionEnd    = "app.session_compact_end"
)

// Compaction reasons.
const (
	ReasonManual    = "manual"
	ReasonThreshold = "threshold"
)

// Compactor guards and runs session compactions for one agent. The in-flight
// flag serializes them, and the failed-at watermark stops an automatic
// compaction from retrying until more history grew the context.
// It is safe for concurrent use.
type Compactor struct {
	cfg   atomic.Pointer[CompactionConfig]
	hooks CompactionHooks

	compacting   atomic.Bool
	reason       atomic.Pointer[compactionRun]
	failedAt     atomic.Int64
	cycleCounter atomic.Uint64
}

// compactionRun is the running compaction's start snapshot, cleared when the
// run returns.
type compactionRun struct {
	reason    string
	startedMs int64
}

// Status returns the running compaction's reason and start time, or false
// when no compaction is in flight.
func (c *Compactor) Status() (reason string, startedMs int64, ok bool) {
	if !c.compacting.Load() {
		return "", 0, false
	}
	run := c.reason.Load()
	if run == nil {
		return "", 0, false
	}
	return run.reason, run.startedMs, true
}

// NewCompactor builds a compaction guard.
func NewCompactor(cfg CompactionConfig, hooks CompactionHooks) *Compactor {
	c := &Compactor{hooks: hooks}
	c.cfg.Store(&cfg)
	return c
}

// SetConfig replaces the compaction policy.
func (c *Compactor) SetConfig(cfg CompactionConfig) { c.cfg.Store(&cfg) }

// Config returns the current policy.
func (c *Compactor) Config() CompactionConfig {
	if current := c.cfg.Load(); current != nil {
		return *current
	}
	return CompactionConfig{}
}

// Due reports whether the active store's context is past the configured share
// of the selected model's usable window. A context no larger than one a
// previous automatic compaction failed at is skipped.
func (c *Compactor) Due(store *sessions.Store) bool {
	cfg := c.Config()
	if store == nil || !cfg.Enabled {
		return false
	}
	tokens := store.ContextTokens()
	if tokens <= int(c.failedAt.Load()) {
		return false
	}
	maxContext, maxOutput := c.hooks.Window()
	trigger := TriggerPercentFor(cfg.TriggerPercent, maxContext)
	return sessions.ShouldCompact(tokens, maxContext, maxOutput, trigger)
}

// SetFailedAt records the context size an automatic compaction failed at.
func (c *Compactor) SetFailedAt(tokens int) { c.failedAt.Store(int64(tokens)) }

// FailedAt returns the failed-at watermark.
func (c *Compactor) FailedAt() int { return int(c.failedAt.Load()) }

// Running reports whether a compaction holds the in-flight flag.
func (c *Compactor) Running() bool { return c.compacting.Load() }

// Reserve claims the in-flight flag for the caller. The caller releases it.
func (c *Compactor) Reserve() bool { return c.compacting.CompareAndSwap(false, true) }

// Release clears the in-flight flag.
func (c *Compactor) Release() { c.compacting.Store(false) }

// Run summarizes the active session and publishes the start, result or error,
// and end events. It reports ErrCompactionRunning without publishing when
// another compaction holds the in-flight flag.
func (c *Compactor) Run(ctx context.Context, reason string) (sessions.CompactionResult, error) {
	return c.RunWith(ctx, reason, "")
}

// RunWith is Run with extra focus instructions appended to the summary prompt.
func (c *Compactor) RunWith(ctx context.Context, reason, instructions string) (sessions.CompactionResult, error) {
	if !c.Reserve() {
		return sessions.CompactionResult{}, ErrCompactionRunning
	}
	defer c.Release()
	c.reason.Store(&compactionRun{reason: reason, startedMs: c.now().UnixMilli()})
	defer c.reason.Store(nil)
	cycle := c.NewCycle()
	cycle.emit(CompactionStart, &CompactionEvent{Reason: reason})
	cfg := c.Config()
	store := c.hooks.Active()
	if store == nil {
		return c.failed(cycle, reason, ErrNoActiveSession)
	}
	tokens := store.ContextTokens()
	summarizer, err := c.hooks.Summarizer(cfg)
	if err != nil {
		return c.failed(cycle, reason, err)
	}
	result, err := store.CompactWith(ctx, cfg.KeepRecentTokens, instructions, summarizer)
	if err != nil {
		if reason == ReasonThreshold {
			c.SetFailedAt(tokens)
		}
		return c.failed(cycle, reason, err)
	}
	c.SetFailedAt(0)
	cycle.emit(CompactionResult, &CompactionEvent{
		Reason:       reason,
		TokensBefore: result.TokensBefore,
		TokensAfter:  result.TokensAfter,
		Summary:      result.Summary,
		DropRows:     result.DroppedRows,
		Usage:        result.Usage,
	})
	cycle.emit(CompactionEnd, &CompactionEvent{
		Reason:       reason,
		TokensBefore: result.TokensBefore,
		TokensAfter:  result.TokensAfter,
	})
	return result, nil
}

func (c *Compactor) failed(cycle *compactionCycle, reason string, err error) (sessions.CompactionResult, error) {
	aborted := errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
	cycle.emit(CompactionErr, &CompactionEvent{Reason: reason, Error: err.Error(), Aborted: aborted})
	cycle.emit(CompactionEnd, &CompactionEvent{Reason: reason, Aborted: aborted})
	return sessions.CompactionResult{}, err
}

// now reads the clock for the running status snapshot and the failed-at
// watermark.
func (c *Compactor) now() time.Time {
	if c.hooks.Now != nil {
		return c.hooks.Now()
	}
	return time.Now()
}

// NewCycle numbers one compaction and its events from sequence 1.
func (c *Compactor) NewCycle() *compactionCycle {
	return &compactionCycle{cycle: c.cycleCounter.Add(1), compactor: c}
}

type compactionCycle struct {
	cycle     uint64
	seq       atomic.Uint64
	compactor *Compactor
}

// EmitError publishes a compaction error event for this cycle, used when a
// request is refused before a cycle's own run starts.
func (c *compactionCycle) EmitError(reason, message string) {
	c.emit(CompactionErr, &CompactionEvent{Reason: reason, Error: message, Aborted: true})
}

func (c *compactionCycle) emit(name string, ev *CompactionEvent) {
	ev.Cycle = c.cycle
	ev.Seq = c.seq.Add(1)
	ev.Type = name
	c.compactor.hooks.Emit(name, ev)
}

// Default trigger shares and the window size where the share drops: a large
// window triggers at 65%, a smaller one at 85%.
const (
	compactionLargeContext        = 200_000
	compactionLargeTriggerPercent = 65
	compactionSmallTriggerPercent = 85
)

// TriggerPercentFor returns the configured share, else the window-derived
// default. A zero or negative window disables the trigger.
func TriggerPercentFor(configured, maxContext int) int {
	if configured > 0 {
		return configured
	}
	if maxContext <= 0 {
		return 0
	}
	if maxContext < compactionLargeContext {
		return compactionSmallTriggerPercent
	}
	return compactionLargeTriggerPercent
}
