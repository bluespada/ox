package app

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/schema/events"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
)

// compactionCycles numbers compactions across the process. Each cycle
// numbers its own events from 1, so a screen that joins mid-run still sees
// the cycle's start at sequence 1.
var compactionCycles atomic.Uint64

// compactionCycle collects the events of one compaction and publishes them
// with a shared cycle number and per-cycle sequence numbers.
type compactionCycle struct {
	cycle uint64
	seq   atomic.Uint64
	app   *App
}

func (a *App) newCompactionCycle() *compactionCycle {
	return &compactionCycle{cycle: compactionCycles.Add(1), app: a}
}

func (c *compactionCycle) emit(name string, body *payload.CompactionPayload) {
	body.Cycle = c.cycle
	body.Seq = c.seq.Add(1)
	body.Type = name
	c.app.publishCompaction(name, *body)
}

// compactionSummarizer drives a fresh, tool-less agent instance for one
// summarization call, so the session store stays free of provider code.
type compactionSummarizer struct {
	model  transport.Model
	stream agent.StreamFunc
	effort string
}

// Summarize implements sessions.Summarizer. The agent runs tool-less, so a
// tool call or a length stop ends the run as a summarization failure rather
// than a retry.
func (s compactionSummarizer) Summarize(ctx context.Context, system, prompt string) (string, *transport.Usage, error) {
	var result struct {
		text  string
		usage *transport.Usage
		err   error
	}
	runner := agent.New(agent.Options{
		OnStep: func(step agent.Step) error {
			if step.Message.Role != transport.RoleAssistant {
				return nil
			}
			switch {
			case step.StopReason == transport.StopReasonLength:
				result.err = ErrCompactionTruncated
			case len(step.Message.ToolCalls) > 0:
				result.err = ErrCompactionToolCall
			case step.Message.Text == "":
				result.err = ErrCompactionEmpty
			default:
				result.text = step.Message.Text
				result.usage = step.Usage
				return nil
			}
			return result.err
		},
	})
	request := &transport.Request{
		Model:    s.model,
		System:   system,
		Messages: []transport.Message{{Role: transport.RoleUser, Text: prompt}},
		Effort:   s.effort,
	}
	if _, err := runner.Run(ctx, s.stream, request, nil); err != nil {
		if result.err != nil {
			return "", nil, result.err
		}
		return "", nil, err
	}
	if result.err != nil {
		return "", nil, result.err
	}
	if result.text == "" {
		return "", nil, ErrCompactionEmpty
	}
	return result.text, result.usage, nil
}

// compactionSummarizerFor builds the summarizer for the configured compaction
// model and effort, falling back to the session's.
func (a *App) compactionSummarizerFor() (compactionSummarizer, error) {
	selected, err := a.selectCurrentModel()
	if err != nil {
		return compactionSummarizer{}, err
	}
	settings := a.compactionConfig()
	if settings.Model != "" {
		selected, err = selectModel(a.currentSnapshot(), settings.Model)
		if err != nil {
			return compactionSummarizer{}, err
		}
	}
	stream, err := selected.streamFunc(a.providerRegistry(), a.httpClient, a.lookupEnv)
	if err != nil {
		return compactionSummarizer{}, err
	}
	effort := a.effort()
	if settings.Effort != "" {
		effort = settings.Effort
	}
	return compactionSummarizer{
		model:  selected.transportModel(),
		stream: stream,
		effort: effort,
	}, nil
}

// compactionConfig returns the compaction settings, defaults when unset.
func (a *App) compactionConfig() config.Compaction {
	if snapshot := a.currentSnapshot(); snapshot != nil && snapshot.Settings != nil && snapshot.Settings.Compaction != nil {
		return *snapshot.Settings.Compaction
	}
	return config.DefaultCompaction()
}

// compactionDue reports whether the active context exceeds the configured
// share of the model's usable window. A context no larger than one an
// automatic compaction already failed on is skipped, so a failing provider is
// retried only after more history grew the context.
func (a *App) compactionDue(store *sessions.Store) bool {
	settings := a.compactionConfig()
	if !settings.EnabledValue() {
		return false
	}
	selected, err := a.selectCurrentModel()
	if err != nil {
		return false
	}
	tokens := store.ContextTokens()
	if tokens <= int(a.compactFailedAt.Load()) {
		return false
	}
	trigger := settings.TriggerPercentFor(selected.model.MaxContext)
	return sessions.ShouldCompact(tokens, selected.model.MaxContext, selected.model.MaxOutput, trigger)
}

// compactSession runs one compaction on its own goroutine, so the render
// goroutine only applies the resulting events. A compaction already in flight
// wins; the second request is reported and skipped.
func (a *App) compactSession(ctx context.Context, reason string) {
	ranch.Go(func() {
		if _, err := a.compactActiveSession(ctx, reason); errors.Is(err, ErrCompactionRunning) {
			a.newCompactionCycle().emit(events.EventSessionCompactErr, &payload.CompactionPayload{
				Reason:  reason,
				Error:   ErrCompactionRunning.Error(),
				Aborted: true,
			})
		}
	})
}

// compactActiveSession summarizes the active session and publishes the start,
// result or error, and end events. It reports ErrCompactionRunning without
// publishing when another compaction holds the in-flight flag.
func (a *App) compactActiveSession(ctx context.Context, reason string) (sessions.CompactionResult, error) {
	if !a.compacting.CompareAndSwap(false, true) {
		return sessions.CompactionResult{}, ErrCompactionRunning
	}
	defer a.compacting.Store(false)
	cycle := a.newCompactionCycle()
	cycle.emit(events.EventSessionCompactStart, &payload.CompactionPayload{Reason: reason})
	store := a.activeStore()
	if store == nil {
		return a.compactionFailed(cycle, reason, ErrNoActiveSession)
	}
	tokens := store.ContextTokens()
	summarizer, err := a.compactionSummarizerFor()
	if err != nil {
		return a.compactionFailed(cycle, reason, err)
	}
	settings := a.compactionConfig()
	result, err := store.Compact(ctx, settings.KeepRecentTokensValue(), summarizer)
	if err != nil {
		if reason == payload.ReasonThreshold {
			a.compactFailedAt.Store(int64(tokens))
		}
		return a.compactionFailed(cycle, reason, err)
	}
	a.compactFailedAt.Store(0)
	cycle.emit(events.EventSessionCompactResult, &payload.CompactionPayload{
		Reason:       reason,
		TokensBefore: result.TokensBefore,
		TokensAfter:  result.TokensAfter,
		Summary:      result.Summary,
		DropRows:     result.DroppedRows,
		Usage:        result.Usage,
	})
	cycle.emit(events.EventSessionCompact, &payload.CompactionPayload{
		Reason:       reason,
		TokensBefore: result.TokensBefore,
		TokensAfter:  result.TokensAfter,
	})
	return result, nil
}

func (a *App) compactionFailed(cycle *compactionCycle, reason string, err error) (sessions.CompactionResult, error) {
	aborted := errors.Is(err, context.Canceled) || ctxAborted(err)
	cycle.emit(events.EventSessionCompactErr, &payload.CompactionPayload{Reason: reason, Error: err.Error(), Aborted: aborted})
	cycle.emit(events.EventSessionCompact, &payload.CompactionPayload{Reason: reason, Aborted: aborted})
	return sessions.CompactionResult{}, err
}

func ctxAborted(err error) bool {
	return errors.Is(err, context.DeadlineExceeded)
}

func (a *App) publishCompaction(name string, ev payload.CompactionPayload) {
	if a.bus == nil {
		return
	}
	_ = a.bus.Emit(name, ev)
}
