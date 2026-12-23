package app

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/commands"
	"github.com/bluespada/ox/internal/tui/state"
)

func TestShouldClearTranscriptWhenClearCommandSubmitted(t *testing.T) {
	c, store := newTestController()
	started := false
	c.run = func(_ context.Context, _ string, _ turnOutput, _ turnHooks) error {
		started = true
		return nil
	}
	state.Note(store, "old entry")
	state.SetDraft(store, "/clear ")

	c.submit("/clear")

	if started {
		t.Fatal("turn started for /clear, want the command to run instead")
	}
	if len(store.Get().Entries) != 0 {
		t.Fatalf("entries = %+v, want the transcript cleared", store.Get().Entries)
	}
	if store.Get().Draft != "" {
		t.Fatalf("draft = %q, want cleared after the command ran", store.Get().Draft)
	}
}

func TestShouldRefuseClearWhileTurnBusy(t *testing.T) {
	c, store := newTestController()
	release := make(chan struct{})
	c.run = func(_ context.Context, _ string, _ turnOutput, _ turnHooks) error {
		<-release
		return nil
	}
	c.submit("hello")
	state.Note(store, "keep me")

	c.submit("/clear")
	close(release)
	waitIdle(t, c)

	kept, refused := false, false
	for _, entry := range store.Get().Entries {
		if entry.Text == "keep me" {
			kept = true
		}
		if entry.Role == state.RoleSystem && strings.Contains(entry.Text, "cannot clear") {
			refused = true
		}
	}
	if !kept {
		t.Fatalf("entries = %+v, want the transcript kept during a turn", store.Get().Entries)
	}
	if !refused {
		t.Fatalf("entries = %+v, want a note that clear was refused", store.Get().Entries)
	}
}

func TestShouldStopScreenWhenQuitCommandSubmitted(t *testing.T) {
	c, store := newTestController()
	quits := 0
	c.app.quit = func() { quits++ }
	state.SetDraft(store, "/quit")

	c.submit("/quit")

	if quits != 1 {
		t.Fatalf("quits = %d, want 1", quits)
	}
	if store.Get().Draft != "" {
		t.Fatalf("draft = %q, want cleared", store.Get().Draft)
	}
}

func TestShouldListCommandsWhenHelpCommandSubmitted(t *testing.T) {
	c, store := newTestController()
	state.SetDraft(store, "/help")

	c.submit("/help")

	if len(store.Get().Entries) != 1 {
		t.Fatalf("entries = %+v, want one help note", store.Get().Entries)
	}
	text := store.Get().Entries[0].Text
	for _, want := range []string{"/help", "/clear", "/quit"} {
		if !strings.Contains(text, want) {
			t.Fatalf("help = %q, want it to list %s", text, want)
		}
	}
}

func TestShouldSendToModelWhenSlashWordIsNotACommand(t *testing.T) {
	c, _ := newTestController()
	started := make(chan string, 1)
	release := make(chan struct{})
	c.run = func(_ context.Context, prompt string, _ turnOutput, _ turnHooks) error {
		started <- prompt
		<-release
		return nil
	}

	c.submit("/unknown thing")
	if got := <-started; got != "/unknown thing" {
		t.Fatalf("started = %q, want the unknown command sent to the model", got)
	}
	close(release)
	waitIdle(t, c)
}

func TestShouldOfferEveryCommandInTheCompletionList(t *testing.T) {
	a := &App{commands: commands.Builtin()}
	offered := a.screenCommands()
	for _, cmd := range a.commandRegistry().List() {
		found := false
		for _, item := range offered {
			if item.Value == cmd.Name {
				found = true
			}
		}
		if !found {
			t.Fatalf("offered = %+v, want command %q completable", offered, cmd.Name)
		}
	}
}
