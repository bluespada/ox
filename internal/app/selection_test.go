package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/transport"
)

func TestShouldSetModelAndPublishSelection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writePromptFile(t, filepath.Join(home, ".ox", "settings.json"),
		`{"defaultModel":"openai/base","defaultEffort":"low"}`)
	writePromptFile(t, filepath.Join(home, ".ox", "models.json"),
		`{"providers":{"openai":{"models":{"base":{"name":"Base"},"gpt":{"name":"GPT"}}}}}`)
	ctx := context.Background()
	hub := transport.New()
	defer hub.Close()
	rt := newRuntimeService()
	defer rt.shutdown()
	pool := newAgentPool(ctx, hub, rt, &Options{})
	defer pool.Close()
	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	stream, unsubscribe := hub.Subscribe(protocol.SubscribeRequest{Channel: protocol.ChannelAgent, SessionID: ref.SessionID, FromSeq: hub.Seq(protocol.ChannelAgent)})
	defer unsubscribe()

	selection, err := pool.SetModel(ctx, ref.SessionID, "openai/gpt", "high")
	if err != nil {
		t.Fatalf("SetModel() error = %v", err)
	}
	if selection.Model != "openai/gpt" || selection.Effort != "high" {
		t.Fatalf("SetModel() = %+v, want openai/gpt high", selection)
	}
	select {
	case ev := <-stream:
		if ev.Topic != protocol.TopicModelChanged {
			t.Fatalf("event topic = %q, want %q", ev.Topic, protocol.TopicModelChanged)
		}
		var payload protocol.ModelPayload
		if err := ev.Decode(&payload); err != nil {
			t.Fatalf("decode payload: %v", err)
		}
		if payload != selection {
			t.Fatalf("event payload = %+v, want %+v", payload, selection)
		}
	case <-time.After(time.Second):
		t.Fatal("SetModel() published no event to the agent channel")
	}

	selection, err = pool.SetModel(ctx, ref.SessionID, "", "")
	if err != nil {
		t.Fatalf("SetModel(defaults) error = %v", err)
	}
	if selection.Model != "openai/base" || selection.Effort != "low" {
		t.Fatalf("SetModel(defaults) = %+v, want openai/base low", selection)
	}
	if _, err := pool.SetModel(ctx, ref.SessionID, "openai/missing", "high"); err == nil {
		t.Fatal("SetModel(unknown model) error = nil, want an error")
	}
	if _, err := pool.SetModel(ctx, ref.SessionID, "openai/gpt", "bogus"); !errors.Is(err, protocol.ErrInvalidEffort) {
		t.Fatalf("SetModel(bogus effort) error = %v, want ErrInvalidEffort", err)
	}
	if _, err := pool.SetModel(ctx, "missing", "openai/gpt", "high"); err == nil {
		t.Fatal("SetModel(unknown agent) error = nil, want an error")
	}
}

func TestShouldLeaveAgentRefSelectionEmptyWhenSessionNeverChose(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writePromptFile(t, filepath.Join(home, ".ox", "settings.json"),
		`{"defaultModel":"openai/base","defaultEffort":"low"}`)
	writePromptFile(t, filepath.Join(home, ".ox", "models.json"),
		`{"providers":{"openai":{"models":{"base":{"name":"Base"}}}}}`)
	ctx := context.Background()
	hub := transport.New()
	defer hub.Close()
	rt := newRuntimeService()
	defer rt.shutdown()
	pool := newAgentPool(ctx, hub, rt, &Options{})
	defer pool.Close()

	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}

	if ref.Model != "" || ref.Effort != "" {
		t.Fatalf("ref = %+v, want no selection before the session chose one", ref)
	}
}

func TestShouldCarrySavedSelectionOnAgentRefWhenSessionIsLive(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writePromptFile(t, filepath.Join(home, ".ox", "settings.json"),
		`{"defaultModel":"openai/base","defaultEffort":"low"}`)
	writePromptFile(t, filepath.Join(home, ".ox", "models.json"),
		`{"providers":{"openai":{"models":{"base":{"name":"Base"},"gpt":{"name":"GPT"}}}}}`)
	ctx := context.Background()
	hub := transport.New()
	defer hub.Close()
	rt := newRuntimeService()
	defer rt.shutdown()
	pool := newAgentPool(ctx, hub, rt, &Options{})
	defer pool.Close()
	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	if _, err := pool.SetModel(ctx, ref.SessionID, "openai/gpt", "high"); err != nil {
		t.Fatalf("SetModel() error = %v", err)
	}

	again, err := pool.NewAgent(ctx, "", ref.SessionID, "", false, false)

	if err != nil {
		t.Fatalf("NewAgent(live session) error = %v", err)
	}
	if again.Model != "openai/gpt" || again.Effort != "high" {
		t.Fatalf("ref selection = %q/%q, want openai/gpt high", again.Model, again.Effort)
	}
}

func TestShouldRestoreSavedSelectionWhenResumingSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writePromptFile(t, filepath.Join(home, ".ox", "settings.json"),
		`{"defaultModel":"openai/base","defaultEffort":"low"}`)
	writePromptFile(t, filepath.Join(home, ".ox", "models.json"),
		`{"providers":{"openai":{"wireApi":"openai-responses","baseUrl":"http://127.0.0.1:1","models":{"base":{"name":"Base"},"gpt":{"name":"GPT"}}}}}`)
	ctx := context.Background()
	hub := transport.New()
	defer hub.Close()
	rt := newRuntimeService()
	defer rt.shutdown()
	pool := newAgentPool(ctx, hub, rt, &Options{})
	ref, err := pool.NewAgent(ctx, "", "", t.TempDir(), false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	if _, err := pool.SetModel(ctx, ref.SessionID, "openai/gpt", "high"); err != nil {
		t.Fatalf("SetModel() error = %v", err)
	}
	pool.Close()

	resumed := newAgentPool(ctx, hub, rt, &Options{})
	defer resumed.Close()
	got, err := resumed.NewAgent(ctx, "", ref.SessionID, "", true, false)
	if err != nil {
		t.Fatalf("NewAgent(resume) error = %v", err)
	}
	if got.Model != "openai/gpt" || got.Effort != "high" {
		t.Fatalf("resumed ref selection = %q/%q, want openai/gpt high", got.Model, got.Effort)
	}
	svc := resumed.agents[got.SessionID]
	setup, err := turnSetup(rt, svc.cwd, svc.sessions, &svc.prompts, "", nil)()
	if err != nil {
		t.Fatalf("turnSetup() error = %v", err)
	}
	if setup.Model.ID != "gpt" || setup.Effort != "high" {
		t.Fatalf("turn setup = %q/%q, want gpt high", setup.Model.ID, setup.Effort)
	}
}
