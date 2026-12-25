package app

import (
	"fmt"
	"slices"

	"github.com/bluespada/ox/internal/commands"
	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/schema/events/payload"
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

// effortLevels are the reasoning effort values the providers accept.
var effortLevels = config.EffortLevels

// Models implements commands.Host.
func (c *turnController) Models() []string { return c.app.modelRefs() }

// Model implements commands.Host.
func (c *turnController) Model() string {
	selected, err := c.app.selectCurrentModel()
	if err != nil {
		return ""
	}
	return selected.providerID + "/" + selected.modelID
}

// SetModel implements commands.Host.
func (c *turnController) SetModel(ref string) error {
	selected, err := selectModel(c.app.currentSnapshot(), ref)
	if err != nil {
		return err
	}
	c.app.modelOverrideSet(selected.providerID + "/" + selected.modelID)
	effort := c.app.fitEffort(&selected)
	if effort != c.app.effort() {
		c.app.effortOverrideSet(effort)
	}
	if err := c.app.persistSettings(); err != nil {
		return err
	}
	status := c.store.Get().Status
	status.Model = selected.providerID + "/" + selected.modelID
	status.ContextWindow = selected.model.MaxContext
	status.Effort = effort
	state.SetStatus(c.store, status)
	return nil
}

// Efforts implements commands.Host.
func (c *turnController) Efforts() []string {
	if selected, err := c.app.selectCurrentModel(); err == nil {
		return c.app.modelEfforts(&selected)
	}
	return effortLevels
}

// Effort implements commands.Host.
func (c *turnController) Effort() string {
	if selected, err := c.app.selectCurrentModel(); err == nil {
		return c.app.fitEffort(&selected)
	}
	return c.app.effort()
}

// SetEffort implements commands.Host.
func (c *turnController) SetEffort(level string) error {
	if selected, err := c.app.selectCurrentModel(); err == nil {
		if !config.EffortOffered(selected.model, level) {
			return fmt.Errorf("%w: %q", ErrInvalidEffort, level)
		}
	} else if !slices.Contains(effortLevels, level) {
		return fmt.Errorf("%w: %q", ErrInvalidEffort, level)
	}
	c.app.effortOverrideSet(level)
	if err := c.app.persistSettings(); err != nil {
		return err
	}
	status := c.store.Get().Status
	status.Effort = level
	state.SetStatus(c.store, status)
	return nil
}

// Compact implements commands.Host.
func (c *turnController) Compact() { c.app.compactSession(c.ctx, payload.ReasonManual) }

// ClearTranscript implements commands.Host.
func (c *turnController) ClearTranscript() { state.ClearTranscript(c.store) }

// Note implements commands.Host.
func (c *turnController) Note(text string) { state.Note(c.store, text) }

// Quit implements commands.Host.
func (c *turnController) Quit() { c.app.requestQuit() }

// NewSession implements commands.Host.
func (c *turnController) NewSession() error {
	c.app.newSession()
	state.ResetStatusFigures(c.store, state.StatusFigures{})
	c.syncStatusModel()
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
	c.replayFigures()
	c.syncStatusModel()
	return nil
}

// syncStatusModel sets the status line's model, effort, and context window
// from the current selection, so a resume or a new session shows them.
func (c *turnController) syncStatusModel() {
	status := c.store.Get().Status
	if selected, err := c.app.selectCurrentModel(); err == nil {
		status.Model = selected.providerID + "/" + selected.modelID
		status.ContextWindow = selected.model.MaxContext
	} else {
		status.Model = ""
		status.ContextWindow = 0
	}
	status.Effort = c.app.effort()
	state.SetStatus(c.store, status)
}

// Sessions implements commands.Host.
func (c *turnController) Sessions(query string) []commands.SessionRow {
	return c.app.sessionRows(1, query)
}

// OpenSessionPicker implements commands.Host.
func (c *turnController) OpenSessionPicker() {
	state.OpenSessions(c.store, c.app.sessionItems(0, ""))
}

// ToggleShortcuts implements commands.Host.
func (c *turnController) ToggleShortcuts() { state.ToggleShortcuts(c.store) }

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
			Model:     row.Model,
			Effort:    row.Effort,
		})
	}
	return items
}

// replayTranscript replaces the transcript with the active store's entries.
func (c *turnController) replayTranscript() {
	var entries []state.Entry
	if store := c.app.activeStore(); store != nil {
		entries = replayEntries(store.ActiveEntries())
	}
	state.LoadTranscript(c.store, entries)
}

// replayFigures restores the status line's context, cache, and spend
// figures from the resumed session's saved entries, so they read as the
// conversation left them instead of resetting until the next response.
func (c *turnController) replayFigures() {
	store := c.app.activeStore()
	if store == nil {
		state.ResetStatusFigures(c.store, state.StatusFigures{})
		return
	}
	window := c.app.contextWindow()
	state.ResetStatusFigures(c.store, state.RollupUsage(savedUsage(store.Entries(), window)))
}

// savedUsage projects saved session entries into the usage records the
// status figures roll up. Only responses with usage count.
func savedUsage(entries []sessions.Entry, window int) []state.UsageRecord {
	records := make([]state.UsageRecord, 0, len(entries))
	for _, entry := range entries {
		if entry.Usage == nil {
			continue
		}
		records = append(records, state.UsageRecord{Usage: *entry.Usage, ContextWindow: window})
	}
	return records
}

// replayEntries turns saved session entries into transcript entries. A tool
// message carries only its result, so its arguments come from the assistant
// message that called it, and an assistant message with only tool calls adds
// no row: the live screen drops that empty placeholder when the call starts.
// A compaction entry replays as the compact row it was drawn as live.
func replayEntries(saved []sessions.Entry) []state.Entry {
	args := make(map[string]string)
	for _, entry := range saved {
		if entry.Message == nil {
			continue
		}
		for _, call := range entry.Message.ToolCalls {
			args[call.ID] = string(call.Arguments)
		}
	}
	entries := make([]state.Entry, 0, len(saved))
	var compact *state.Entry
	for _, entry := range saved {
		if entry.Compaction != nil {
			row := state.Entry{
				Role:         state.RoleCompact,
				Text:         entry.Compaction.Summary,
				TokensBefore: entry.Compaction.TokensBefore,
				TokensAfter:  entry.Compaction.TokensAfter,
			}
			compact = &row
			continue
		}
		if entry.Message == nil {
			continue
		}
		msg := *entry.Message
		switch msg.Role {
		case transport.RoleUser:
			entries = append(entries, state.Entry{Role: state.RoleUser, Text: msg.Text})
		case transport.RoleAssistant:
			if msg.Text == "" {
				continue
			}
			entries = append(entries, state.Entry{Role: state.RoleAssistant, Text: msg.Text})
		case transport.RoleTool:
			row := state.Entry{Role: state.RoleTool, Name: msg.ToolName, Args: args[msg.ToolCallID], Result: msg.Text}
			if msg.IsError {
				row.Result = ""
				row.Error = msg.Text
			}
			entries = append(entries, row)
		}
	}
	if compact != nil {
		entries = append(entries, *compact)
	}
	return entries
}

// requestQuit stops the screen loop. The hook is nil outside a running screen,
// where quitting has nothing to stop.
func (a *App) requestQuit() {
	if a.quit != nil {
		a.quit()
	}
}
