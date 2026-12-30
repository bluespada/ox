package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/completion"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func startModelsApp(t *testing.T, models ...protocol.ModelInfo) (*App, *poolFake) {
	t.Helper()
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.models = models
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })
	waitFor(t, "models", func() bool { return len(app.models.Get()) == len(models) })
	return app, fake
}

func TestShouldCompleteModelRefsFromTheServerList(t *testing.T) {
	app, fake := startModelsApp(t,
		protocol.ModelInfo{Ref: "openai/gpt", Name: "GPT"},
		protocol.ModelInfo{Ref: "anthropic/claude", Name: "Claude"},
	)
	app.Composer.Replace(0, 0, "/model ")
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()
	if !h.WaitText("openai/gpt") || !h.WaitText("anthropic/claude") {
		t.Fatalf("screen = %q, want both model refs in the menu", h.Text())
	}
	if got := fake.modelsQuery(); got != "" {
		t.Fatalf("Models query = %q, want empty for the full list", got)
	}

	app.Composer.Replace(0, len(app.Composer.Draft()), "/model openai/gpt")
	item, ok := app.shell.Completions.Selected()
	if !ok || item.Value != "openai/gpt" || item.Detail != "GPT" {
		t.Fatalf("Selected() = %+v, %v; want openai/gpt", item, ok)
	}
}

func TestShouldCompleteEffortsForTheSelectedModelOnly(t *testing.T) {
	app, fake := startModelsApp(t,
		protocol.ModelInfo{Ref: "openai/gpt", Name: "GPT", Efforts: []string{"low", "high"}},
		protocol.ModelInfo{Ref: "anthropic/claude", Name: "Claude", Efforts: []string{"medium"}},
	)
	previous := tuistate.UI.Get()
	t.Cleanup(func() { tuistate.UI.Set(previous) })
	tuistate.UI.Update(func(s *tuistate.UIState) { s.Model = "openai/gpt" })
	app.requestEfforts()
	waitFor(t, "efforts", func() bool { return len(app.efforts.Get().Levels) == 2 })

	app.Composer.Replace(0, 0, "/effort ")
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()
	if !h.WaitText("low") || !h.WaitText("high") {
		t.Fatalf("screen = %q, want the openai/gpt effort levels", h.Text())
	}
	if strings.Contains(h.Text(), "medium") {
		t.Fatalf("screen = %q, want no effort level from another model", h.Text())
	}
	if got := fake.modelsQuery(); got != "openai/gpt" {
		t.Fatalf("Models query = %q, want the selected model ref", got)
	}

	tuistate.UI.Update(func(s *tuistate.UIState) { s.Model = "anthropic/claude" })
	app.requestEfforts()
	waitFor(t, "effort levels for the new model", func() bool {
		level := app.efforts.Get()
		return level.Model == "anthropic/claude" && len(level.Levels) == 1 && level.Levels[0] == "medium"
	})
	app.queryCompletions(app.Composer.Draft(), app.Composer.Cursor())
	item, ok := app.shell.Completions.Selected()
	if !ok || item.Value != "medium" {
		t.Fatalf("Selected() = %+v, %v; want medium for claude", item, ok)
	}
}

func TestShouldInsertTheEffortWithTab(t *testing.T) {
	app, _ := startModelsApp(t,
		protocol.ModelInfo{Ref: "openai/gpt", Name: "GPT", Efforts: []string{"low", "high"}},
	)
	previous := tuistate.UI.Get()
	t.Cleanup(func() { tuistate.UI.Set(previous) })
	tuistate.UI.Update(func(s *tuistate.UIState) { s.Model = "openai/gpt" })
	app.requestEfforts()
	waitFor(t, "efforts", func() bool { return len(app.efforts.Get().Levels) == 2 })

	app.Composer.Replace(0, 0, "/effort ")
	app.Composer.Replace(0, len(app.Composer.Draft()), "/effort lo")
	if _, ok := app.shell.Completions.Selected(); !ok {
		t.Fatal("Selected() = closed, want the effort menu open")
	}
	app.handleKey(ranch.Key{Code: ranch.KeyTab})
	if got := app.Composer.Draft(); got != "/effort low " {
		t.Fatalf("draft = %q, want %q", got, "/effort low ")
	}
}

func TestShouldRefreshModelsWhenReloadIsPublished(t *testing.T) {
	app, fake := startModelsApp(t, protocol.ModelInfo{Ref: "openai/gpt", Name: "GPT"})
	fake.mu.Lock()
	fake.models = append(fake.models, protocol.ModelInfo{Ref: "openai/new", Name: "New"})
	fake.mu.Unlock()
	envelope := protocol.Envelope{
		Channel:   protocol.ChannelAgent,
		SessionID: "session-1",
		Topic:     protocol.TopicReload,
	}
	fake.hub.Publish(&envelope)
	waitFor(t, "refreshed models", func() bool { return len(app.models.Get()) == 2 })
}

func TestShouldReturnNoEffortsWithoutASelectedModel(t *testing.T) {
	app := NewTUI(&Options{})
	got := app.completions.Complete(completion.Query{Sigil: completion.SigilArg, Command: "/effort", Text: ""})
	if len(got) != 0 {
		t.Fatalf("Complete(/effort) = %+v, want none without a server selection", got)
	}
}

func TestShouldSetTheContextWindowWhenTheSelectedModelIsKnown(t *testing.T) {
	previousUI := tuistate.UI.Get()
	previousUsage := tuistate.Usage.Get()
	t.Cleanup(func() {
		tuistate.UI.Set(previousUI)
		tuistate.Usage.Set(previousUsage)
	})
	tuistate.UI.Set(tuistate.UIState{})
	tuistate.Usage.Set(protocol.UsageState{})
	app, _ := startModelsApp(t,
		protocol.ModelInfo{Ref: "openai/gpt", Name: "GPT", MaxContext: 128000},
	)
	app.setSelection(protocol.ModelPayload{Model: "openai/gpt"})
	if got := tuistate.Usage.Get().ContextWindow; got != 128000 {
		t.Fatalf("ContextWindow = %d, want 128000 from the selected model", got)
	}
}

func TestShouldFuzzyMatchModelsAndRankTheValueHigher(t *testing.T) {
	app, _ := startModelsApp(t,
		protocol.ModelInfo{Ref: "openai/gpt", Name: "Claude helper"},
		protocol.ModelInfo{Ref: "anthropic/claude", Name: "Claude"},
	)
	app.Composer.Replace(0, 0, "/model claude")
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()
	if !h.WaitText("anthropic/claude") {
		t.Fatalf("screen = %q, want the fuzzy match for claude", h.Text())
	}
	item, ok := app.shell.Completions.Selected()
	if !ok || item.Value != "anthropic/claude" {
		t.Fatalf("Selected() = %+v, %v; want the value match ranked first", item, ok)
	}
}

func TestShouldCompleteModelsFromScatteredLetters(t *testing.T) {
	app, _ := startModelsApp(t,
		protocol.ModelInfo{Ref: "anthropic/claude-opus-5-5", Name: "Opus"},
		protocol.ModelInfo{Ref: "openai/gpt", Name: "GPT"},
	)
	app.Composer.Replace(0, 0, "/model aop")
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()
	if !h.WaitText("anthropic/claude-opus-5-5") || strings.Contains(h.Text(), "openai/gpt") {
		t.Fatalf("screen = %q, want only the fuzzy match", h.Text())
	}
}

func TestShouldLeaveContextWindowAloneWhenTheSelectedModelIsUnknown(t *testing.T) {
	previousUI := tuistate.UI.Get()
	previousUsage := tuistate.Usage.Get()
	t.Cleanup(func() {
		tuistate.UI.Set(previousUI)
		tuistate.Usage.Set(previousUsage)
	})
	tuistate.UI.Set(tuistate.UIState{})
	tuistate.Usage.Set(protocol.UsageState{ContextWindow: 64000})
	app, _ := startModelsApp(t, protocol.ModelInfo{Ref: "openai/gpt", Name: "GPT"})
	app.setSelection(protocol.ModelPayload{Model: "other/model"})
	if got := tuistate.Usage.Get().ContextWindow; got != 64000 {
		t.Fatalf("ContextWindow = %d, want 64000 untouched for an unknown model", got)
	}
}
