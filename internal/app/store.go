package app

import (
	"github.com/bluespada/ox/internal/core/sessions"
)

// ensureStore returns the active session store, creating a new session on
// first use. A turn starts in a fresh session until one is resumed or opened.
func (a *App) ensureStore() (*sessions.Store, error) {
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	if a.store != nil {
		return a.store, nil
	}
	if a.opts.NoSession {
		return nil, nil
	}
	root := a.sessionsRoot
	if root == "" {
		var err error
		root, err = sessions.DefaultRoot()
		if err != nil {
			return nil, err
		}
	}
	store, err := sessions.CreateStore(root, a.cwd, sessions.StoreOptions{})
	if err != nil {
		return nil, err
	}
	a.store = store
	return store, nil
}

// activeStore returns the current session store without creating one.
func (a *App) activeStore() *sessions.Store {
	a.storeMu.Lock()
	defer a.storeMu.Unlock()
	return a.store
}

// closeStore closes the active session store, if any.
func (a *App) closeStore() {
	a.storeMu.Lock()
	store := a.store
	a.store = nil
	a.storeMu.Unlock()
	if store != nil {
		_ = store.Close()
	}
}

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

// resumeSession opens an existing session by ID and makes it active.
func (a *App) resumeSession(id string) error {
	root := a.sessionsRoot
	if root == "" {
		var err error
		root, err = sessions.DefaultRoot()
		if err != nil {
			return err
		}
	}
	store, err := sessions.OpenStore(root, id, sessions.StoreOptions{})
	if err != nil {
		return err
	}
	a.storeMu.Lock()
	previous := a.store
	a.store = store
	a.storeMu.Unlock()
	if previous != nil {
		_ = previous.Close()
	}
	// The session's saved model and effort become the runtime choices, so the
	// next turn and the status line match what the resumed session used.
	a.modelOverrideSet(store.Model())
	a.effortOverrideSet(store.Effort())
	return nil
}
