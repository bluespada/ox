package app

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/commands"
	"github.com/bluespada/ox/internal/schema/transport"
	"github.com/bluespada/ox/internal/tui/state"
)

// commandRegistry returns the slash commands the screen completes and
// dispatches, falling back to the built-in set.
func (a *App) commandRegistry() *commands.Registry {
	if a.commands != nil {
		return a.commands
	}
	return commands.Builtin()
}

// dispatch runs the slash command in prompt and reports whether it did. An
// unknown /word is not a command, so it is sent to the model as typed.
func (c *turnController) dispatch(prompt string) bool {
	return c.app.commandRegistry().Dispatch(prompt, c)
}

// Busy implements commands.Host.
func (c *turnController) Busy() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.busy
}

// ResetDraft implements commands.Host.
func (c *turnController) ResetDraft() {
	state.SetDraft(c.store, "")
	state.SetCursor(c.store, ranch.InputCursor{})
}

// ClearTranscript implements commands.Host.
func (c *turnController) ClearTranscript() { state.ClearTranscript(c.store) }

// Note implements commands.Host.
func (c *turnController) Note(text string) { state.Note(c.store, text) }

// Quit implements commands.Host.
func (c *turnController) Quit() { c.app.requestQuit() }

// NewSession implements commands.Host.
func (c *turnController) NewSession() error {
	c.app.newSession()
	return nil
}

// ResumeSession implements commands.Host.
func (c *turnController) ResumeSession(id string) error {
	resolved, err := c.app.resolveSession(id)
	if err != nil {
		return err
	}
	if err := c.app.resumeSession(resolved); err != nil {
		return err
	}
	c.replayTranscript()
	return nil
}

// Sessions implements commands.Host.
func (c *turnController) Sessions(query string) []commands.SessionRow {
	return c.app.sessionRows(0, query)
}

// OpenSessionPicker implements commands.Host.
func (c *turnController) OpenSessionPicker() {
	state.OpenSessions(c.store, c.app.sessionItems(0, ""))
}

func (a *App) sessionItems(tab int, query string) []state.SessionItem {
	rows := a.sessionRows(tab, query)
	items := make([]state.SessionItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, state.SessionItem{
			ID:        row.ID,
			CWD:       row.CWD,
			Preview:   row.Preview,
			UpdatedAt: row.UpdatedAt,
			Age:       compactAge(row.UpdatedAt, a.now()),
			Entries:   row.Entries,
			Turns:     row.Turns,
		})
	}
	return items
}

// replayTranscript replaces the transcript with the active store's messages.
func (c *turnController) replayTranscript() {
	var entries []state.Entry
	if store := c.app.activeStore(); store != nil {
		for _, msg := range store.Transcript() {
			entries = append(entries, transcriptEntry(msg))
		}
	}
	state.LoadTranscript(c.store, entries)
}

func transcriptEntry(msg transport.Message) state.Entry {
	switch msg.Role {
	case transport.RoleUser:
		return state.Entry{Role: state.RoleUser, Text: msg.Text}
	case transport.RoleAssistant:
		return state.Entry{Role: state.RoleAssistant, Text: msg.Text}
	default:
		return state.Entry{Role: state.RoleTool, Name: msg.ToolName, Text: msg.Text}
	}
}

// requestQuit stops the screen loop. The hook is nil outside a running screen,
// where quitting has nothing to stop.
func (a *App) requestQuit() {
	if a.quit != nil {
		a.quit()
	}
}
