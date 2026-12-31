package agent

import (
	"errors"
	"strings"
	"sync/atomic"

	"github.com/bluespada/ox/internal/core/sessions"
)

var (
	// ErrSessionNotFound reports a session query that matched no session.
	ErrSessionNotFound = errors.New("agent: no session matched")
	// ErrSessionAmbiguous reports a session query matching more than one.
	ErrSessionAmbiguous = errors.New("agent: more than one session matched")
)

// SessionRow is one session the resume picker lists.
type SessionRow struct {
	ID        string
	CWD       string
	Title     string
	Preview   string
	UpdatedAt string
	Entries   int
	Turns     int
	Model     string
	Effort    string
}

// SessionConfig selects the sessions store and the workspace its rows are
// filtered by.
type SessionConfig struct {
	Root      string
	CWD       string
	NoSession bool
	// ID seeds the first created session with this ID instead of minting a
	// fresh one.
	ID string
	// ParentSessionID names the session that spawned this one; empty marks a
	// root session.
	ParentSessionID string
	// Catalog is the shared, watcher-backed session catalog. When nil the
	// manager reads the sessions root directly on every lookup.
	Catalog *sessions.Catalog
}

// sessionSlot is the active store plus the ownership flag that says whether
// the manager opened it.
type sessionSlot struct {
	store *sessions.Store
}

// SessionManager owns which sessions.Store is active for one agent: creation
// on first use, close, new, resume, the session's model and effort selection,
// and lookup by exact, prefix, or unique substring query. It is safe for
// concurrent use and takes no locks.
type SessionManager struct {
	cfg       SessionConfig
	slot      atomic.Pointer[sessionSlot]
	selection SelectionStore
}

// NewSessionManager builds a manager with no active store.
func NewSessionManager(cfg SessionConfig) *SessionManager {
	return &SessionManager{cfg: cfg}
}

func (m *SessionManager) root() (string, error) {
	if m.cfg.Root != "" {
		return m.cfg.Root, nil
	}
	return sessions.DefaultRoot()
}

// Ensure returns the active store, creating a new session on first use. A
// manager with NoSession enabled creates an in-memory session with a generated
// ID instead of a durable one.
func (m *SessionManager) Ensure() (*sessions.Store, error) {
	if slot := m.slot.Load(); slot != nil {
		return slot.store, nil
	}
	if m.cfg.NoSession {
		store, err := sessions.CreateMemoryStore(m.cfg.CWD, sessions.StoreOptions{ID: m.cfg.ID, ParentSessionID: m.cfg.ParentSessionID})
		if err != nil {
			return nil, err
		}
		if !m.slot.CompareAndSwap(nil, &sessionSlot{store: store}) {
			_ = store.Close()
			return m.slot.Load().store, nil
		}
		return store, nil
	}
	root, err := m.root()
	if err != nil {
		return nil, err
	}
	store, err := sessions.CreateStore(root, m.cfg.CWD, sessions.StoreOptions{ID: m.cfg.ID, ParentSessionID: m.cfg.ParentSessionID})
	if err != nil {
		return nil, err
	}
	if !m.slot.CompareAndSwap(nil, &sessionSlot{store: store}) {
		_ = store.Close()
		return m.slot.Load().store, nil
	}
	return store, nil
}

// Adopt makes an already-open store the active session, closing any previous
// one and loading the store's saved selection. A caller that opened the store
// itself, such as a daemon restoring a session, hands ownership to the manager
// this way.
func (m *SessionManager) Adopt(store *sessions.Store) {
	previous := m.slot.Swap(&sessionSlot{store: store})
	if previous != nil && previous.store != store {
		_ = previous.store.Close()
	}
	m.selection.store(Selection{Model: store.Model(), Effort: store.Effort()})
}

// Selection returns the session's current model and effort: the last choice
// saved on the session, or the zero value when the session follows the
// configured defaults.
func (m *SessionManager) Selection() Selection {
	return m.selection.Override()
}

// SetSelection records the session's model and effort choice in the session
// meta doc, creating the session store on first use so a choice made before
// the first turn survives a resume. A failed write leaves the current
// selection unchanged.
func (m *SessionManager) SetSelection(model, effort string) error {
	store, err := m.Ensure()
	if err != nil {
		return err
	}
	if err := store.SetSessionSettings(model, effort); err != nil {
		return err
	}
	m.selection.store(Selection{Model: store.Model(), Effort: store.Effort()})
	return nil
}

// Active returns the current store without creating one.
func (m *SessionManager) Active() *sessions.Store {
	if slot := m.slot.Load(); slot != nil {
		return slot.store
	}
	return nil
}

// Close closes and clears the active store and its selection.
func (m *SessionManager) Close() {
	previous := m.slot.Swap(nil)
	if previous != nil && previous.store != nil {
		_ = previous.store.Close()
	}
	m.selection.Clear()
}

// New ends the active session so the next turn starts a fresh one.
func (m *SessionManager) New() { m.Close() }

// Resume opens an existing session by ID and makes it active.
func (m *SessionManager) Resume(id string) error {
	root, err := m.root()
	if err != nil {
		return err
	}
	store, err := sessions.OpenStore(root, id, sessions.StoreOptions{})
	if err != nil {
		return err
	}
	m.Adopt(store)
	return nil
}

// SessionCWD returns the working directory of the active session store, or
// fallback when no store is open.
func (m *SessionManager) SessionCWD(fallback string) string {
	if slot := m.slot.Load(); slot != nil && slot.store != nil {
		if cwd := slot.store.CWD(); cwd != "" {
			return cwd
		}
	}
	return fallback
}

// Rows lists the sessions matching query. When tab is 0 the list is limited
// to the current workspace; any other tab lists every workspace.
func (m *SessionManager) Rows(tab int, query string) []SessionRow {
	return m.rows(tab, query, 0)
}

// rows is Rows with an optional limit on the number of rows returned.
func (m *SessionManager) rows(tab int, query string, limit int) []SessionRow {
	root, err := m.root()
	if err != nil {
		return nil
	}
	q := sessions.SessionQuery{Root: root, Query: query, Limit: limit}
	if tab == 0 {
		q.CWD = m.cfg.CWD
	}
	var summaries []sessions.Summary
	if m.cfg.Catalog != nil {
		summaries, err = m.cfg.Catalog.Search(q)
	} else {
		summaries, err = sessions.Search(q)
	}
	if err != nil {
		return nil
	}
	rows := make([]SessionRow, 0, len(summaries))
	for i := range summaries {
		summary := &summaries[i]
		rows = append(rows, SessionRow{
			ID:        summary.ID,
			CWD:       summary.CWD,
			Title:     summary.Title,
			Preview:   summary.Preview,
			UpdatedAt: summary.UpdatedAt,
			Entries:   summary.Entries,
			Turns:     summary.Turns,
			Model:     summary.Model,
			Effort:    summary.Effort,
		})
	}
	return rows
}

// Resolve turns a resume query into one session ID. An exact ID wins;
// otherwise a unique prefix or unique substring match resolves.
func (m *SessionManager) Resolve(query string) (string, error) {
	rows := m.Rows(1, query)
	if len(rows) == 0 {
		return "", ErrSessionNotFound
	}
	for i := range rows {
		if rows[i].ID == query {
			return rows[i].ID, nil
		}
	}
	var prefix []SessionRow
	for i := range rows {
		if strings.HasPrefix(rows[i].ID, query) {
			prefix = append(prefix, rows[i])
		}
	}
	switch {
	case len(prefix) == 1:
		return prefix[0].ID, nil
	case len(prefix) > 1:
		return "", ErrSessionAmbiguous
	case len(rows) == 1:
		return rows[0].ID, nil
	}
	return "", ErrSessionAmbiguous
}
