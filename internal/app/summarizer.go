package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

// summaryRunner runs one summarization request through a provider stream and
// returns the assistant text with its usage.
type summaryRunner func(ctx context.Context, system, prompt string) (string, *protocol.Usage, error)

type runnerSummarizer struct {
	run summaryRunner
}

// newRunnerSummarizer wraps a summary runner as a sessions.Summarizer.
func newRunnerSummarizer(run summaryRunner) *runnerSummarizer {
	return &runnerSummarizer{run: run}
}

// Summarize implements sessions.Summarizer.
func (s *runnerSummarizer) Summarize(ctx context.Context, system, prompt string) (string, *protocol.Usage, error) {
	return s.run(ctx, system, prompt)
}

var _ sessions.Summarizer = (*runnerSummarizer)(nil)

// summaryTimeout bounds one summarizer turn when the caller passes no deadline.
const summaryTimeout = 5 * time.Minute

// spawnSummarizer runs each summarization as one ephemeral child agent
// spawned under the session being compacted: the child gets the summary
// system prompt, runs without tools, and returns its final text. A configured
// compaction model/effort selects the child's model instead of the session's.
type spawnSummarizer struct {
	pool   *agentPool
	parent string
	model  string
	effort string
}

// newSpawnSummarizer builds a summarizer over pool for the session parent,
// running the child with cfg's model and effort when set.
func newSpawnSummarizer(pool *agentPool, parent string, cfg agent.CompactionConfig) (*spawnSummarizer, error) {
	if pool == nil || parent == "" {
		return nil, errors.New("app: summarizer needs a pool and a parent session")
	}
	return &spawnSummarizer{pool: pool, parent: parent, model: cfg.Model, effort: cfg.Effort}, nil
}

// Summarize implements sessions.Summarizer.
func (s *spawnSummarizer) Summarize(ctx context.Context, system, prompt string) (string, *protocol.Usage, error) {
	return s.pool.summarizeWith(ctx, s.parent, s.model, s.effort, system, prompt)
}

// summarizeWith spawns an ephemeral child under parentID with an optional
// model and effort override, sends it prompt with the given system prompt,
// waits for its turn to end, and returns the assistant text and usage. The
// child is always closed.
func (p *agentPool) summarizeWith(ctx context.Context, parentID, model, effort, system, prompt string) (string, *protocol.Usage, error) {
	if p.summarizeFunc != nil {
		return p.summarizeFunc(ctx, parentID, system, prompt)
	}
	ref, err := p.Spawn(ctx, parentID, true, system)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = p.CloseAgent(ctx, ref.SessionID) }()
	if model != "" || effort != "" {
		if _, err := p.SetModel(ctx, ref.SessionID, model, effort); err != nil {
			return "", nil, err
		}
	}
	sub, cancel := p.hub.Subscribe(protocol.SubscribeRequest{
		Channel:   protocol.ChannelAgent,
		SessionID: ref.SessionID,
		FromSeq:   ref.Seq,
	})
	defer cancel()
	if _, err := p.SubmitInput(ctx, ref.SessionID, prompt); err != nil {
		return "", nil, err
	}
	var text strings.Builder
	var usage *protocol.Usage
	timeout := time.NewTimer(summaryTimeout)
	defer timeout.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", nil, ctx.Err()
		case <-timeout.C:
			return "", nil, errors.New("app: summarizer timed out")
		case env, ok := <-sub:
			if !ok {
				return "", nil, errors.New("app: summarizer stream closed")
			}
			var ev protocol.TurnEvent
			if err := env.Decode(&ev); err != nil {
				continue
			}
			switch ev.Topic {
			case protocol.TopicTextDelta:
				text.WriteString(ev.Text)
			case protocol.TopicUsage:
				if ev.TurnUsage != nil {
					usage = ev.TurnUsage
				} else if ev.Usage != nil {
					usage = ev.Usage
				}
			case protocol.TopicTurnEnd:
				if ev.Error != "" {
					return "", nil, errors.New(ev.Error)
				}
				return text.String(), usage, nil
			case protocol.TopicTurnCanceled:
				return "", nil, context.Canceled
			}
		}
	}
}
