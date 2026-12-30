package agent

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldReportNoCompactionStatusWhenIdle(t *testing.T) {
	probe := &compactionProbe{}
	c := NewCompactor(CompactionConfig{Enabled: true}, probe.hooks(1000, 100))

	reason, startedMs, ok := c.Status()

	if ok || reason != "" || startedMs != 0 {
		t.Fatalf("Status() = %q/%d/%v, want idle", reason, startedMs, ok)
	}
}

func TestShouldReportTheRunningCompactionWhenARunIsInFlight(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	store := newCompactionStore(t)
	probe := compactionProbe{active: store}
	hooks := probe.hooks(1000, 100)
	hooks.Now = func() time.Time { return time.UnixMilli(1700000000000) }
	hooks.Summarizer = func(CompactionConfig) (sessions.Summarizer, error) {
		return blockingSummarizer{started: started, release: release}, nil
	}
	c := NewCompactor(CompactionConfig{Enabled: true, KeepRecentTokens: 1}, hooks)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = c.RunWith(context.Background(), ReasonThreshold, "")
	}()
	<-started

	reason, startedMs, ok := c.Status()

	if !ok || reason != ReasonThreshold || startedMs != 1700000000000 {
		t.Fatalf("Status() = %q/%d/%v, want threshold/1700000000000/true", reason, startedMs, ok)
	}
	close(release)
	<-done
	if _, _, ok := c.Status(); ok {
		t.Fatal("Status() still reports a compaction after the run returned")
	}
}

type blockingSummarizer struct {
	started chan struct{}
	release chan struct{}
}

func (s blockingSummarizer) Summarize(context.Context, string, string) (string, *protocol.Usage, error) {
	close(s.started)
	<-s.release
	return "summary", nil, nil
}
