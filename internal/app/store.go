package app

import (
	"github.com/bluespada/ox/internal/core/agent"
	"github.com/bluespada/ox/internal/core/sessions"
)

// sessionManager returns the agent's session manager, building it on first
// use from the app's workspace and root.
func (a *App) sessionManager() *agent.SessionManager {
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	if a.sessions == nil {
		a.sessions = agent.NewSessionManager(agent.SessionConfig{
			Root:      a.sessionsRoot,
			CWD:       a.cwd,
			NoSession: a.opts.NoSession,
		})
	}
	return a.sessions
}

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
