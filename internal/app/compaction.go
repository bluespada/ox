package app

import (
	"context"
	"errors"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/schema/events/payload"
	"github.com/bluespada/ox/internal/schema/transport"
)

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
	id, err := agent.NewID(time.Now(), nil)
	if err != nil {
		return "", nil, err
	}
	runner := agent.New(id, agent.Options{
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

// compactor returns the agent's compaction guard, building it on first use.
func (a *App) compactorGuard() *agent.Compactor {
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	if a.compactor == nil {
		a.compactor = agent.NewCompactor(a.compactionConfig(), agent.CompactionHooks{
			Active:     a.activeStore,
			Summarizer: a.compactionSummarizer,
			Window:     a.compactionWindow,
			Emit:       a.emitCompaction,
		})
	}
	return a.compactor
}

// compactionConfig returns the compaction settings, defaults when unset.
func (a *App) compactionConfig() agent.CompactionConfig {
	settings := config.DefaultCompaction()
	if snapshot := a.currentSnapshot(); snapshot != nil && snapshot.Settings != nil && snapshot.Settings.Compaction != nil {
		settings = *snapshot.Settings.Compaction
	}
	return agent.CompactionConfig{
		Enabled:          settings.EnabledValue(),
		TriggerPercent:   settings.TriggerPercent,
		KeepRecentTokens: settings.KeepRecentTokensValue(),
		Model:            settings.Model,
		Effort:           settings.Effort,
	}
}

// compactionWindow returns the selected model's context window and output cap.
func (a *App) compactionWindow() (maxContext, maxOutput int) {
	selected, err := a.selectCurrentModel()
	if err != nil {
		return 0, 0
	}
	return selected.model.MaxContext, selected.model.MaxOutput
}

// compactionSummarizer builds the summarizer for the configured compaction
// model and effort, falling back to the session's.
func (a *App) compactionSummarizer(cfg agent.CompactionConfig) (sessions.Summarizer, error) {
	selected, err := a.selectCurrentModel()
	if err != nil {
		return nil, err
	}
	if cfg.Model != "" {
		selected, err = selectModel(a.currentSnapshot(), cfg.Model)
		if err != nil {
			return nil, err
		}
	}
	stream, err := selected.streamFunc(a.providerRegistry(), a.httpClient, a.lookupEnv)
	if err != nil {
		return nil, err
	}
	effort := a.effort()
	if cfg.Effort != "" {
		effort = cfg.Effort
	}
	return compactionSummarizer{
		model:  selected.transportModel(),
		stream: stream,
		effort: effort,
	}, nil
}

// emitCompaction publishes a compaction lifecycle event on the bus, stamped
// with the agent ID.
func (a *App) emitCompaction(name string, ev *agent.CompactionEvent) {
	if a.bus == nil {
		return
	}
	_ = a.bus.Emit(name, payload.CompactionPayload{
		Agent:        a.agentID.String(),
		Cycle:        ev.Cycle,
		Seq:          ev.Seq,
		Type:         ev.Type,
		Reason:       ev.Reason,
		TokensBefore: ev.TokensBefore,
		TokensAfter:  ev.TokensAfter,
		Summary:      ev.Summary,
		DropRows:     ev.DropRows,
		Error:        ev.Error,
		Usage:        ev.Usage,
		Aborted:      ev.Aborted,
	})
}

// compactionDue reports whether the active context exceeds the configured
// share of the model's usable window.
func (a *App) compactionDue(store *sessions.Store) bool {
	guard := a.compactorGuard()
	guard.SetConfig(a.compactionConfig())
	return guard.Due(store)
}

// compactSession runs one compaction as a blocking pool job, so the provider
// call never escapes the pool bound and the caller returns at once. A
// compaction already in flight wins; the second request is reported and
// skipped.
func (a *App) compactSession(ctx context.Context, reason string) {
	pool := a.runtimeLayer().pool
	if err := pool.SubmitBlocking(ctx, func(jobCtx context.Context) error {
		if _, err := a.compactActiveSession(jobCtx, reason); errors.Is(err, ErrCompactionRunning) {
			a.compactorGuard().NewCycle().EmitError(reason, ErrCompactionRunning.Error())
		}
		return nil
	}); err != nil {
		a.compactorGuard().NewCycle().EmitError(reason, err.Error())
	}
}

// compactActiveSession summarizes the active session and publishes the start,
// result or error, and end events. It reports ErrCompactionRunning without
// publishing when another compaction holds the in-flight flag.
func (a *App) compactActiveSession(ctx context.Context, reason string) (sessions.CompactionResult, error) {
	guard := a.compactorGuard()
	guard.SetConfig(a.compactionConfig())
	return guard.Run(ctx, reason)
}
