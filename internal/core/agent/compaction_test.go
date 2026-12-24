package agent

import (
	"context"
	"errors"
	"testing"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/schema/transport"
)

type recordingSummarizer struct {
	text string
	err  error
}

func (s recordingSummarizer) Summarize(context.Context, string, string) (string, *transport.Usage, error) {
	return s.text, nil, s.err
}

type compactionProbe struct {
	active       *sessions.Store
	events       []CompactionEvent
	err          error
	summarizeErr error
}

func (p *compactionProbe) hooks(maxContext, maxOutput int) CompactionHooks {
	return CompactionHooks{
		Active: func() *sessions.Store { return p.active },
		Summarizer: func(CompactionConfig) (sessions.Summarizer, error) {
			if p.err != nil {
				return nil, p.err
			}
			return recordingSummarizer{text: "summary", err: p.summarizeErr}, nil
		},
		Window: func() (int, int) { return maxContext, maxOutput },
		Emit: func(name string, ev *CompactionEvent) {
			p.events = append(p.events, CompactionEvent{Type: name, Cycle: ev.Cycle, Seq: ev.Seq, Reason: ev.Reason, Error: ev.Error, TokensBefore: ev.TokensBefore, TokensAfter: ev.TokensAfter})
		},
	}
}

func TestShouldRejectCompactionWhenOneIsInFlight(t *testing.T) {
	probe := &compactionProbe{}
	c := NewCompactor(CompactionConfig{Enabled: true}, probe.hooks(1000, 100))
	if !c.Reserve() {
		t.Fatal("Reserve() = false on a fresh compactor, want true")
	}

	_, err := c.Run(context.Background(), ReasonManual)

	if !errors.Is(err, ErrCompactionRunning) {
		t.Fatalf("Run() error = %v, want ErrCompactionRunning", err)
	}
	if !c.Running() {
		t.Fatal("Running() = false after the rejected call, want the in-flight owner untouched")
	}
	c.Release()
	if _, err := c.Run(context.Background(), ReasonManual); err == nil {
		t.Fatal("Run() after Release = nil, want to proceed")
	}
}

func TestShouldPublishStartResultAndEndWhenCompactionRuns(t *testing.T) {
	store := newCompactionStore(t)
	probe := &compactionProbe{active: store}
	c := NewCompactor(CompactionConfig{Enabled: true, KeepRecentTokens: 1}, probe.hooks(1000, 100))

	if _, err := c.Run(context.Background(), ReasonManual); err != nil {
		t.Fatalf("Run() error = %v, want success", err)
	}

	if len(probe.events) != 3 {
		t.Fatalf("events = %d, want start, result, end", len(probe.events))
	}
	want := []string{CompactionStart, CompactionResult, CompactionEnd}
	for i, name := range want {
		if probe.events[i].Type != name {
			t.Errorf("event %d = %q, want %q", i, probe.events[i].Type, name)
		}
		if probe.events[i].Cycle != 1 || probe.events[i].Seq != uint64(i+1) {
			t.Errorf("event %d cycle/seq = %d/%d, want 1/%d", i, probe.events[i].Cycle, probe.events[i].Seq, i+1)
		}
	}
	if c.FailedAt() != 0 {
		t.Errorf("FailedAt() = %d, want 0 after success", c.FailedAt())
	}
	if c.Running() {
		t.Error("Running() = true after Run returned, want released")
	}
}

func TestShouldPublishStartAndErrorWhenCompactionFails(t *testing.T) {
	store := newCompactionStore(t)
	probe := &compactionProbe{active: store, err: errors.New("provider down")}
	c := NewCompactor(CompactionConfig{Enabled: true, KeepRecentTokens: 1}, probe.hooks(1000, 100))

	if _, err := c.Run(context.Background(), ReasonManual); err == nil {
		t.Fatal("Run() error = nil, want the summarizer failure")
	}

	want := []string{CompactionStart, CompactionErr, CompactionEnd}
	if len(probe.events) != len(want) {
		t.Fatalf("events = %d, want %d", len(probe.events), len(want))
	}
	for i, name := range want {
		if probe.events[i].Type != name {
			t.Errorf("event %d = %q, want %q", i, probe.events[i].Type, name)
		}
	}
	if probe.events[1].Error != "provider down" {
		t.Errorf("error event = %q, want provider down", probe.events[1].Error)
	}
}

func TestShouldRecordFailedAtWhenThresholdCompactionFails(t *testing.T) {
	store := newCompactionStore(t)
	probe := &compactionProbe{active: store, summarizeErr: errors.New("boom")}
	c := NewCompactor(CompactionConfig{Enabled: true, KeepRecentTokens: 1}, probe.hooks(1000, 100))
	tokens := store.ContextTokens()

	if _, err := c.Run(context.Background(), ReasonThreshold); err == nil {
		t.Fatal("Run() error = nil, want failure")
	}

	if got := c.FailedAt(); got != tokens {
		t.Errorf("FailedAt() = %d, want %d", got, tokens)
	}
}

func TestShouldNotRecordFailedAtWhenManualCompactionFails(t *testing.T) {
	store := newCompactionStore(t)
	probe := &compactionProbe{active: store, err: errors.New("boom")}
	c := NewCompactor(CompactionConfig{Enabled: true, KeepRecentTokens: 1}, probe.hooks(1000, 100))

	if _, err := c.Run(context.Background(), ReasonManual); err == nil {
		t.Fatal("Run() error = nil, want failure")
	}

	if got := c.FailedAt(); got != 0 {
		t.Errorf("FailedAt() = %d, want 0 after a failed manual compaction", got)
	}
}

func TestShouldClearFailedAtWhenCompactionSucceeds(t *testing.T) {
	store := newCompactionStore(t)
	probe := &compactionProbe{active: store}
	c := NewCompactor(CompactionConfig{Enabled: true, KeepRecentTokens: 1}, probe.hooks(1000, 100))
	c.SetFailedAt(store.ContextTokens())

	if _, err := c.Run(context.Background(), ReasonManual); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	if got := c.FailedAt(); got != 0 {
		t.Errorf("FailedAt() = %d, want 0 after success", got)
	}
}

func TestShouldReportNoActiveSessionWhenCompactingWithoutStore(t *testing.T) {
	probe := &compactionProbe{}
	c := NewCompactor(CompactionConfig{Enabled: true}, probe.hooks(1000, 100))

	if _, err := c.Run(context.Background(), ReasonManual); !errors.Is(err, ErrNoActiveSession) {
		t.Fatalf("Run() error = %v, want ErrNoActiveSession", err)
	}
}

func TestShouldReportNotDueWhenDisabled(t *testing.T) {
	store := newCompactionStore(t)
	probe := &compactionProbe{active: store}
	c := NewCompactor(CompactionConfig{Enabled: false, TriggerPercent: 1}, probe.hooks(100, 10))

	if c.Due(store) {
		t.Fatal("Due() = true with compaction disabled, want false")
	}
}

func TestShouldReportDueWhenContextCrossesShare(t *testing.T) {
	store := newCompactionStore(t)
	probe := &compactionProbe{active: store}
	tokens := store.ContextTokens()
	c := NewCompactor(CompactionConfig{Enabled: true, TriggerPercent: 1}, probe.hooks(tokens*10, 10))

	if !c.Due(store) {
		t.Fatalf("Due() = false with %d tokens over a 1%% share of %d, want true", tokens, tokens*10)
	}
}

func TestShouldSkipDueWhenContextIsAtTheFailedWatermark(t *testing.T) {
	store := newCompactionStore(t)
	probe := &compactionProbe{active: store}
	tokens := store.ContextTokens()
	c := NewCompactor(CompactionConfig{Enabled: true, TriggerPercent: 1}, probe.hooks(tokens*10, 10))
	c.SetFailedAt(tokens)

	if c.Due(store) {
		t.Fatal("Due() = true at the failed watermark, want false until more history grows")
	}
}

func TestShouldReportNotDueWhenWindowUnknown(t *testing.T) {
	store := newCompactionStore(t)
	probe := &compactionProbe{active: store}
	c := NewCompactor(CompactionConfig{Enabled: true, TriggerPercent: 50}, probe.hooks(0, 128))

	if c.Due(store) {
		t.Fatal("Due() = true with no window, want false")
	}
}

func TestShouldDeriveTriggerShareWhenUnset(t *testing.T) {
	if got := TriggerPercentFor(0, 100_000); got != 85 {
		t.Errorf("TriggerPercentFor(0, 100000) = %d, want 85", got)
	}
	if got := TriggerPercentFor(0, 400_000); got != 65 {
		t.Errorf("TriggerPercentFor(0, 400000) = %d, want 65", got)
	}
	if got := TriggerPercentFor(50, 400_000); got != 50 {
		t.Errorf("TriggerPercentFor(50, 400000) = %d, want the configured 50", got)
	}
	if got := TriggerPercentFor(0, 0); got != 0 {
		t.Errorf("TriggerPercentFor(0, 0) = %d, want 0", got)
	}
}

func newCompactionStore(t *testing.T) *sessions.Store {
	t.Helper()
	store, err := sessions.CreateStore(t.TempDir(), "/work/proj", sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore error: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	for range 2 {
		message := transport.Message{Role: transport.RoleUser, Text: string(make([]byte, 4000))}
		if _, err := store.AppendMessage(&message, sessions.MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage error: %v", err)
		}
	}
	return store
}
