package app

import (
	"context"
	"errors"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

// errCompactionUnavailable reports a compaction requested while the session
// has no store yet.
var errCompactionUnavailable = errors.New("app: compaction needs a session")

// compactionPolicy reads the compaction settings and the session selection and
// maps them to the compactor policy.
func compactionPolicy(cwd string, sessions *agent.SessionManager) (agent.CompactionConfig, error) {
	snapshot, err := config.Load(cwd)
	if err != nil {
		return agent.CompactionConfig{}, err
	}
	var compaction *config.Compaction
	if snapshot != nil && snapshot.Settings != nil {
		compaction = snapshot.Settings.Compaction
	}
	selection := sessions.Selection()
	model, effort := selection.Model, selection.Effort
	trigger := 0
	if compaction != nil {
		trigger = compaction.TriggerPercent
		// A configured compaction model replaces the session selection and
		// falls back to the configured default effort when the effort is unset.
		if compaction.Model != "" {
			model, effort = compaction.Model, compaction.Effort
		} else if compaction.Effort != "" && effort == "" {
			effort = compaction.Effort
		}
	}
	return agent.CompactionConfig{
		Enabled:          compaction.EnabledValue(),
		TriggerPercent:   trigger,
		KeepRecentTokens: compaction.KeepRecentTokensValue(),
		Model:            model,
		Effort:           effort,
	}, nil
}

// newCompactor builds the compactor of one agentService. The summarizer is a
// spawned ephemeral child under the session being compacted; the window comes
// from the selected model each run, so a model switch changes the trigger.
func newCompactor(pool *agentPool, svc *agentService) *agent.Compactor {
	hooks := agent.CompactionHooks{
		Active: func() *sessions.Store { return svc.sessions.Active() },
		Window: func() (int, int) {
			snapshot, err := config.Load(svc.cwd)
			if err != nil {
				return 0, 0
			}
			current := svc.sessions.Selection()
			sel, err := config.Select(snapshot, current.Model, current.Effort)
			if err != nil {
				return 0, 0
			}
			return sel.Model.MaxContext, sel.Model.MaxOutput
		},
		Summarizer: func(cfg agent.CompactionConfig) (sessions.Summarizer, error) {
			return newSpawnSummarizer(pool, svc.session, cfg)
		},
		Emit: func(name string, ev *agent.CompactionEvent) {
			svc.emitCompaction(protocol.Topic(name), protocol.CompactionPayload{
				Cycle:        ev.Cycle,
				Reason:       ev.Reason,
				TokensBefore: ev.TokensBefore,
				TokensAfter:  ev.TokensAfter,
				Summary:      ev.Summary,
				DropRows:     ev.DropRows,
				Error:        ev.Error,
				Aborted:      ev.Aborted,
			})
		},
	}
	return agent.NewCompactor(agent.CompactionConfig{}, hooks)
}

// reloadCompactionPolicy reads the current settings into the compactor, so
// settings edits land on the next compaction without a restart.
func (s *agentService) reloadCompactionPolicy() {
	if cfg, err := compactionPolicy(s.cwd, s.sessions); err == nil {
		s.compactor.SetConfig(cfg)
	}
}

// runBeforeTurn runs an automatic compaction when the policy says the session
// is due. It is the ServiceOptions.Compact hook.
func (s *agentService) runBeforeTurn(ctx context.Context, store *sessions.Store) {
	if s.systemOverride != "" {
		// Helper agents such as the summarizer never compact themselves.
		return
	}
	s.reloadCompactionPolicy()
	if !s.compactor.Due(store) {
		return
	}
	_, _ = s.compactor.Run(ctx, agent.ReasonThreshold)
}

// emitCompaction publishes one compaction lifecycle event on the agent
// channel of this session.
func (s *agentService) emitCompaction(topic protocol.Topic, payload protocol.CompactionPayload) {
	if s.hub == nil {
		return
	}
	envelope := (&protocol.Envelope{
		Channel:   protocol.ChannelAgent,
		SessionID: s.session,
		Topic:     topic,
	}).Marshal(payload)
	s.hub.Publish(&envelope)
}

// runManualCompaction runs one manual compaction on the service worker, after
// any canceled turn has finished and committed. It is the ServiceOptions
// CompactRun hook.
func (s *agentService) runManualCompaction(ctx context.Context, store *sessions.Store, instructions string) (sessions.CompactionResult, error) {
	if store == nil {
		return sessions.CompactionResult{}, errCompactionUnavailable
	}
	s.reloadCompactionPolicy()
	return s.compactor.RunWith(ctx, agent.ReasonManual, instructions)
}
