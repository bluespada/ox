package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/completion"
)

func startSkillsApp(t *testing.T, skills ...protocol.Skill) (*App, *poolFake) {
	t.Helper()
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.skills = skills
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })
	waitFor(t, "skills", func() bool { return len(app.skills.Get()) == len(skills) })
	return app, fake
}

func TestShouldCompleteSkillsAnywhereInTheDraft(t *testing.T) {
	app, _ := startSkillsApp(t, protocol.Skill{Name: "teach-me", Description: "explain a concept"})
	app.Composer.Replace(0, 0, "line one\nsee $te")
	h := rentest.Render(t, app, rentest.Size{Width: 80, Height: 20})
	defer h.Close()

	if !h.WaitText("$teach-me") || !h.WaitText("explain a concept") {
		t.Fatalf("screen = %q, want the $skill menu on the second line", h.Text())
	}
	if !h.WaitText("↕ move") || !h.WaitText("⇥  complete") {
		t.Fatalf("screen = %q, want move and complete hints for a skill picker", h.Text())
	}
	if strings.Contains(h.Text(), "↵ run") {
		t.Fatalf("screen = %q, want no run hint for a skill picker", h.Text())
	}
	item, ok := app.shell.Completions.Selected()
	if !ok || item.Value != "$teach-me" || item.Detail != "explain a concept" {
		t.Fatalf("Selected() = %+v, %v; want $teach-me", item, ok)
	}
}

func TestShouldNotOpenTheCommandMenuOffTheFirstLine(t *testing.T) {
	app, _ := startSkillsApp(t)
	app.Composer.Replace(0, 0, "say /new")
	if item, ok := app.shell.Completions.Selected(); ok {
		t.Fatalf("Selected() = %+v, want no slash command menu after the first line", item)
	}
}

func TestShouldInsertTheSkillWithEnterInsteadOfRunningIt(t *testing.T) {
	app, _ := startSkillsApp(t, protocol.Skill{Name: "teach-me", Description: "explain a concept"})
	app.Composer.Replace(0, 0, "see $te")
	if _, ok := app.shell.Completions.Selected(); !ok {
		t.Fatal("Selected() = closed, want the skill menu open")
	}
	app.handleKey(ranch.Key{Code: ranch.KeyEnter})
	if got := app.Composer.Draft(); got != "see $teach-me " {
		t.Fatalf("draft = %q, want the skill inserted into the prompt", got)
	}
	if _, ok := app.shell.Completions.Selected(); ok {
		t.Fatal("Selected() = open, want the menu closed after inserting the skill")
	}
}

func TestShouldFuzzyMatchSkillsByFreeText(t *testing.T) {
	app, _ := startSkillsApp(t, protocol.Skill{Name: "teach-me", Description: "explain a concept"})
	for _, query := range []string{"me", "tchm", "concpt"} {
		got := app.completions.Complete(completion.Query{Sigil: completion.SigilSkill, Text: query})
		if len(got) != 1 || got[0].Value != "$teach-me" {
			t.Fatalf("Complete($%s) = %+v, want $teach-me via fuzzy search", query, got)
		}
	}
}

func TestShouldRefreshSkillsWhenReloadIsPublished(t *testing.T) {
	app, fake := startSkillsApp(t, protocol.Skill{Name: "alpha", Description: "first"})
	fake.mu.Lock()
	fake.skills = append(fake.skills, protocol.Skill{Name: "beta", Description: "second"})
	fake.mu.Unlock()

	envelope := protocol.Envelope{
		Channel:   protocol.ChannelAgent,
		SessionID: "session-1",
		Topic:     protocol.TopicReload,
	}
	fake.hub.Publish(&envelope)
	waitFor(t, "refreshed skills", func() bool {
		return len(app.skills.Get()) == 2
	})
}

func TestShouldOpenTheSkillMenuWhenAQueryRunsWithAnEmptyCache(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.skills = []protocol.Skill{{Name: "teach-me", Description: "explain a concept"}}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })
	waitFor(t, "initial skills", func() bool { return len(app.skills.Get()) == 1 })

	// Drop the cache so the query has to refetch, as after a failed first load.
	app.skills.Set(nil)
	app.Composer.Replace(0, 0, "$te")
	app.queryCompletions(app.Composer.Draft(), app.Composer.Cursor())

	waitFor(t, "skill menu", func() bool {
		item, ok := app.shell.Completions.Selected()
		return ok && item.Value == "$teach-me"
	})
}
