package tui

import (
	"context"
	"testing"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldCompleteMentionsFromTheServerSearch(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.mentions = []protocol.MentionFile{{Path: "cmd/ox/main.go"}}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.Composer.Replace(0, 0, "see @ma")
	waitFor(t, "mention menu", func() bool {
		item, ok := app.shell.Completions.Selected()
		return ok && item.Value == "@cmd/ox/main.go"
	})
}

func TestShouldDebounceMentionSearches(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.mentions = []protocol.MentionFile{{Path: "cmd/ox/main.go"}}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	setDraft := func(text string) {
		app.Composer.Replace(0, len(app.Composer.Draft()), text)
	}
	setDraft("@c")
	setDraft("@cm")
	setDraft("@cmd")
	waitFor(t, "mention menu", func() bool {
		item, ok := app.shell.Completions.Selected()
		return ok && item.Value == "@cmd/ox/main.go"
	})
	if calls, query := fake.mentionState(); calls != 1 || query != "cmd" {
		t.Fatalf("mentions calls = %d query %q, want one search for cmd", calls, query)
	}
}

func TestShouldDrillIntoAFolderWhenAcceptingAMentionDirectory(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	fake.mentionResults = map[string][]protocol.MentionFile{
		"":        {{Path: "shared/"}},
		"shared/": {{Path: "shared/pkg/"}, {Path: "shared/README.md"}},
	}
	server.RegisterActions(fake)
	app := NewTUI(&Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.sessionID() == "session-1" })

	app.Composer.Replace(0, 0, "@")
	waitFor(t, "folder listing", func() bool {
		item, ok := app.shell.Completions.Selected()
		return ok && item.Value == "@shared/"
	})
	app.handleCompletionKey(ranch.Key{Code: ranch.KeyTab})
	if got := app.Composer.Draft(); got != "@shared/" {
		t.Fatalf("Draft = %q, want @shared/ without a trailing space", got)
	}
	waitFor(t, "folder children", func() bool {
		item, ok := app.shell.Completions.Selected()
		return ok && item.Value == "@shared/pkg/"
	})
	if _, query := fake.mentionState(); query != "shared/" {
		t.Fatalf("mention query = %q, want shared/", query)
	}
}
