package tui

import (
	"context"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/tui/components/threads"
)

func TestShouldRunNewCommandLocally(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.agent() == "agent-1" })
	app.Threads.Append(threads.Item{Kind: threads.KindUser, Text: "old"})

	app.submit("/new")
	waitFor(t, "new agent", func() bool { return app.agent() == "agent-2" })
	waitFor(t, "cleared transcript", func() bool { return len(app.Threads.Snapshot()) == 0 })
	if accepted := fake.acceptedInput(); len(accepted) != 0 {
		t.Fatalf("accepted input = %v, want the command kept out of the agent input", accepted)
	}
}

func TestShouldQuitLocallyWhenTheClientIsDisconnected(t *testing.T) {
	mem, _, _ := startTestServer(t)
	app := NewTUI(Options{Dial: testDialer(mem)})
	app.Threads.Append(threads.Item{Kind: threads.KindUser, Text: "old"})
	app.submit("/quit")
	time.Sleep(50 * time.Millisecond)
	items := app.Threads.Snapshot()
	if len(items) != 1 || items[0].Text != "old" {
		t.Fatalf("transcript = %+v, want only the old row without a disconnect error", items)
	}
}

func TestShouldKeepCommandsOutOfTheAgentInput(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.agent() == "agent-1" })

	app.submit("/new harder")
	waitFor(t, "new agent", func() bool { return app.agent() == "agent-2" })
	if accepted := fake.acceptedInput(); len(accepted) != 0 {
		t.Fatalf("accepted input = %v, want the command not sent to the agent", accepted)
	}
}

func TestShouldReloadThroughTheServerWithoutTouchingAgentInput(t *testing.T) {
	mem, hub, server := startTestServer(t)
	fake := newPoolFake()
	fake.useHub(hub)
	server.RegisterActions(fake)
	app := NewTUI(Options{Dial: testDialer(mem)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	app.subscribe(ctx)
	waitFor(t, "attach", func() bool { return app.agent() == "agent-1" })

	app.submit("/reload")
	waitFor(t, "reload", func() bool { return fake.reloadCount() == 1 })
	if accepted := fake.acceptedInput(); len(accepted) != 0 {
		t.Fatalf("accepted input = %v, want the command not sent to the agent", accepted)
	}
}
