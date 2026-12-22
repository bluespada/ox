package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/complete"
	"github.com/bluespada/ox/internal/tui/state"
)

func completionApp(t *testing.T) *App {
	commands := []state.Completion{
		{Value: "help", Label: "help", Description: "Show keys"},
		{Value: "model", Label: "model", Description: "Switch model"},
	}
	return newTestApp(t, Options{Complete: complete.Sources{
		Commands: commands,
		Skills:   []state.Completion{{Value: "research", Label: "$research"}},
	}})
}

func screenRows(h interface{ Lines() []string }) []string { return h.Lines() }

func TestCompletionMenuRendersBetweenComposerAndFooter(t *testing.T) {
	app := completionApp(t)
	h := renderScreen(t, app, 60, 16)

	h.Type("/")
	if !h.WaitText("help") {
		t.Fatalf("screen = %q, want the command menu", h.Text())
	}
	rows := screenRows(h)
	menuRow, composerRow, footerRow := -1, -1, -1
	for i, row := range rows {
		switch {
		case strings.Contains(row, "▸ help"):
			menuRow = i
		case strings.Contains(row, "/"):
			if composerRow < 0 {
				composerRow = i
			}
		case strings.Contains(row, "enter send"):
			footerRow = i
		}
	}
	if menuRow < 0 || composerRow < 0 || footerRow < 0 {
		t.Fatalf("rows = %q, want a menu, the composer, and the footer", rows)
	}
	if menuRow < composerRow || menuRow > footerRow {
		t.Fatalf("menu row = %d, want between composer %d and footer %d", menuRow, composerRow, footerRow)
	}
}

func TestCompletionMenuHiddenUntilTokenTyped(t *testing.T) {
	app := completionApp(t)
	h := renderScreen(t, app, 60, 16)

	if strings.Contains(h.Text(), "▸ help") {
		t.Fatalf("screen = %q, want no menu before a token opens it", h.Text())
	}
	h.Type("/")
	if !h.WaitText("▸ help") {
		t.Fatalf("screen = %q, want the menu after typing a slash", h.Text())
	}
	h.Type("zzz")
	if !h.WaitFor(func() bool { return !strings.Contains(h.Text(), "▸ help") }) {
		t.Fatalf("screen = %q, want the menu hidden when nothing matches", h.Text())
	}
}

func TestCompletionMenuAcceptsSelectedItemAndReturnsFocusToComposer(t *testing.T) {
	app := completionApp(t)
	h := renderScreen(t, app, 60, 16)

	h.Type("/")
	h.Press(ranch.Key{Code: ranch.KeyDown})
	h.Press(ranch.Key{Code: ranch.KeyTab})

	if got := app.Store.Get().Draft; got != "/model " {
		t.Fatalf("draft = %q, want /model with a trailing space", got)
	}
	if !h.WaitFor(func() bool { return !strings.Contains(h.Text(), "▸") }) {
		t.Fatalf("screen = %q, want the menu closed after accept", h.Text())
	}
	h.Type("hi")
	if got := app.Store.Get().Draft; got != "/model hi" {
		t.Fatalf("draft = %q, want typing to continue after the accepted value", got)
	}
}

func TestCompletionMenuOffersSkillsWhenDollarTyped(t *testing.T) {
	app := completionApp(t)
	h := renderScreen(t, app, 60, 16)

	h.Type("$re")
	if !h.WaitText("$research") {
		t.Fatalf("screen = %q, want the skill suggestion", h.Text())
	}
	h.Press(ranch.Key{Code: ranch.KeyTab})
	if got := app.Store.Get().Draft; got != "$research " {
		t.Fatalf("draft = %q, want the accepted skill", got)
	}
}

func TestCompletionMenuEnterRunsSelectedCommandDirectly(t *testing.T) {
	app := completionApp(t)
	submitted := make(chan string, 1)
	app.OnSubmit = func(prompt string) { submitted <- prompt }
	h := renderScreen(t, app, 60, 16)

	h.Type("/he")
	if !h.WaitText("▸ help") {
		t.Fatalf("screen = %q, want the help suggestion", h.Text())
	}
	h.Key(ranch.KeyEnter)
	select {
	case prompt := <-submitted:
		if prompt != "/help" {
			t.Fatalf("submitted = %q, want /help", prompt)
		}
	case <-time.After(time.Second):
		t.Fatal("enter did not run the selected command")
	}
	if got := app.Store.Get().Draft; got != "" {
		t.Fatalf("draft = %q, want cleared after the command ran", got)
	}
	if !h.WaitFor(func() bool { return !strings.Contains(h.Text(), "▸ help") }) {
		t.Fatalf("screen = %q, want the menu closed after the command ran", h.Text())
	}
}
