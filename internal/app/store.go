package app

import (
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/sessions"
)

// agentHandle returns the registered Agent for this process's agent ID,
// building the handle on first use. The registry owns the pointers; the
// agents' runtime state lives in each agent's actor.
func (a *App) agentHandle() *Agent {
	if a.state == nil {
		a.state = NewState(a.bus)
		if a.bus != nil {
			a.state.AddListener(localListener{bus: a.bus})
		}
	}
	id := a.agentID.String()
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	if handle := a.state.Agent(id); handle != nil {
		return handle
	}
	handle := &Agent{
		ID:       a.agentID,
		Sessions: agent.NewSessionManager(agent.SessionConfig{Root: a.sessionsRoot, CWD: a.cwd, NoSession: a.opts.NoSession}),
		Compactor: agent.NewCompactor(a.compactionConfig(), agent.CompactionHooks{
			Active:     a.activeStore,
			Summarizer: a.compactionSummarizer,
			Window:     a.compactionWindow,
			Emit:       a.emitCompaction,
		}),
	}
	a.state.AddAgent(handle)
	return handle
}

// sessionManager returns the agent's session manager.
func (a *App) sessionManager() *agent.SessionManager { return a.agentHandle().Sessions }

// ensureStore returns the active session store, creating a new session on
// first use. A turn starts in a fresh session until one is resumed or opened.
func (a *App) ensureStore() (*sessions.Store, error) { return a.sessionManager().Ensure() }

// activeStore returns the current session store without creating one.
func (a *App) activeStore() *sessions.Store { return a.sessionManager().Active() }

// closeStore closes the active session store, if any.
func (a *App) closeStore() { a.sessionManager().Close() }

// newSession ends the active session so the next turn starts a new one.
func (a *App) newSession() {
	a.closeStore()
	a.history = nil
	a.clearOverrides()
}

// persistSettings writes the runtime model and effort choices to the active
// session's meta doc, creating the session on first use so a choice made
// before the first turn still survives a resume.
func (a *App) persistSettings() error {
	store, err := a.ensureStore()
	if err != nil {
		return err
	}
	if store == nil {
		return nil
	}
	return store.SetSessionSettings(a.modelOverrideValue(), a.effortOverrideValue())
}

// resumeSession opens an existing session by ID and makes it active. Its
// saved model and effort become the runtime choices.
func (a *App) resumeSession(id string) error {
	if err := a.sessionManager().Resume(id); err != nil {
		return err
	}
	store := a.activeStore()
	if store == nil {
		return nil
	}
	a.modelOverrideSet(store.Model())
	a.effortOverrideSet(store.Effort())
	return nil
}
