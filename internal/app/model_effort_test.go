package app

import (
	"testing"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/core/sessions"
	"github.com/bluespada/ox/internal/tui/state"
)

func newModelController(t *testing.T) (*turnController, *state.Store) {
	t.Helper()
	env := setupConfig(t, `{"defaultModel":"test/m","defaultEffort":"medium"}`,
		`{"providers":{"test":{"name":"Test","baseUrl":"http://ox.test","wireApi":"openai-completions","key":"sk","models":{"m":{"name":"M","maxContext":1000},"m2":{"name":"M2","maxContext":2000}}}}}`)
	snapshot, err := config.LoadLayers(env.paths)
	if err != nil {
		t.Fatalf("LoadLayers() error = %v", err)
	}
	a := &App{
		cwd:          env.cwd,
		sessionsRoot: t.TempDir(),
		snapshot:     snapshot,
	}
	store := state.New(state.State{})
	c := newTurnController(t.Context(), a, store)
	return c, store
}

func TestShouldSwitchModelWhenModelCommandHasArgument(t *testing.T) {
	c, store := newModelController(t)

	c.submit("/model test/m2")

	if got := store.Get().Status.Model; got != "test/m2" {
		t.Errorf("status model = %q, want test/m2", got)
	}
	if got := store.Get().Status.ContextWindow; got != 2000 {
		t.Errorf("context window = %d, want 2000", got)
	}
	if got := c.Model(); got != "test/m2" {
		t.Errorf("Model() = %q, want test/m2", got)
	}
	if len(store.Get().Entries) != 1 || store.Get().Entries[0].Text != "model: test/m2" {
		t.Errorf("entries = %+v, want one model note", store.Get().Entries)
	}
}

func TestShouldKeepModelWhenModelCommandNamesUnknownRef(t *testing.T) {
	c, store := newModelController(t)

	c.submit("/model test/nope")

	if got := c.Model(); got != "test/m" {
		t.Errorf("Model() = %q, want the original test/m", got)
	}
	entries := store.Get().Entries
	if len(entries) != 1 || entries[0].Text != "could not switch model: app: model not found: \"test/nope\"" {
		t.Errorf("entries = %+v, want a model-not-found note", entries)
	}
}

func TestShouldPersistModelIntoSessionMetaWhenCommandSwitches(t *testing.T) {
	c, _ := newModelController(t)

	c.submit("/model test/m2")

	stored := c.app.activeStore()
	if stored == nil {
		t.Fatal("activeStore() = nil, want a session created for the switch")
	}
	defer func() { _ = stored.Close() }()
	if got := stored.Model(); got != "test/m2" {
		t.Errorf("store Model() = %q, want test/m2", got)
	}
}

func TestShouldRestoreModelAndEffortWhenSessionResumed(t *testing.T) {
	c, store := newModelController(t)
	c.submit("/model test/m2")
	c.submit("/effort high")
	id := c.app.activeStore().ID()
	c.app.closeStore()
	c.app.clearOverrides()

	if err := c.ResumeSession(id); err != nil {
		t.Fatalf("ResumeSession() error = %v", err)
	}
	defer func() { _ = c.app.activeStore().Close() }()

	if got := c.Model(); got != "test/m2" {
		t.Errorf("Model() after resume = %q, want test/m2", got)
	}
	if got := c.Effort(); got != "high" {
		t.Errorf("Effort() after resume = %q, want high", got)
	}
	if got := store.Get().Draft; got != "" {
		t.Errorf("draft = %q, want cleared", got)
	}
	if got := store.Get().Status.Model; got != "test/m2" {
		t.Errorf("status model = %q, want restored test/m2", got)
	}
	if got := store.Get().Status.Effort; got != "high" {
		t.Errorf("status effort = %q, want restored high", got)
	}
}

func TestShouldDropOverridesWhenNewSessionStarts(t *testing.T) {
	c, _ := newModelController(t)
	c.submit("/model test/m2")
	c.submit("/effort high")

	c.submit("/new")

	if got := c.Model(); got != "test/m" {
		t.Errorf("Model() after new = %q, want the configured test/m", got)
	}
	if got := c.Effort(); got != "medium" {
		t.Errorf("Effort() after new = %q, want the configured medium", got)
	}
}

func TestShouldSetEffortWhenEffortCommandHasArgument(t *testing.T) {
	c, store := newModelController(t)

	c.submit("/effort high")

	if got := store.Get().Status.Effort; got != "high" {
		t.Errorf("status effort = %q, want high", got)
	}
	if got := c.Effort(); got != "high" {
		t.Errorf("Effort() = %q, want high", got)
	}
}

func TestShouldRejectEffortWhenEffortCommandNamesUnknownLevel(t *testing.T) {
	c, store := newModelController(t)

	c.submit("/effort bogus")

	if got := c.Effort(); got != "medium" {
		t.Errorf("Effort() = %q, want the configured medium", got)
	}
	entries := store.Get().Entries
	if len(entries) != 1 || entries[0].Text != "could not set effort: app: invalid effort level: \"bogus\"" {
		t.Errorf("entries = %+v, want an invalid-effort note", entries)
	}
}

func TestShouldOfferModelRefsAndEffortLevelsWhenArgsComplete(t *testing.T) {
	a := &App{snapshot: &config.Snapshot{Models: &config.Models{Providers: map[string]config.Provider{
		"test": {Models: map[string]config.Model{"m": {}, "m2": {}}},
		"acme": {Models: map[string]config.Model{"fast": {}}},
	}}}}

	models := a.screenArgs()("model", "")
	if len(models) != 3 || models[0].Value != "acme/fast" || models[2].Value != "test/m2" {
		t.Fatalf("model completions = %+v, want the three refs sorted", models)
	}
	efforts := a.screenArgs()("effort", "")
	if len(efforts) != len(effortLevels) || efforts[0].Value != "off" {
		t.Fatalf("effort completions = %+v, want every level", efforts)
	}
	if none := a.screenArgs()("unknown", ""); none != nil {
		t.Fatalf("unknown command completions = %+v, want nil", none)
	}
}

func TestShouldListSavedModelAndEffortWhenSessionRowsBuilt(t *testing.T) {
	c, _ := newModelController(t)
	c.submit("/model test/m2")
	c.submit("/effort high")
	c.app.closeStore()

	rows := c.app.sessionRows(1, "")
	if len(rows) != 1 {
		t.Fatalf("sessionRows() = %d rows, want 1", len(rows))
	}
	if rows[0].Model != "test/m2" || rows[0].Effort != "high" {
		t.Errorf("row settings = %q/%q, want test/m2/high", rows[0].Model, rows[0].Effort)
	}
	items := c.app.sessionItems(0, "")
	if len(items) != 1 || items[0].Model != "test/m2" || items[0].Effort != "high" {
		t.Fatalf("sessionItems() = %+v, want the saved settings", items)
	}
}

func TestShouldReportNoSettingsWhenSessionNeverChoseAny(t *testing.T) {
	root := t.TempDir()
	store, err := sessions.CreateStore(root, "/work/proj", sessions.StoreOptions{})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	a := &App{cwd: "/work/proj", sessionsRoot: root}

	rows := a.sessionRows(1, "")
	if len(rows) != 1 || rows[0].Model != "" || rows[0].Effort != "" {
		t.Fatalf("sessionRows() = %+v, want one row with no saved settings", rows)
	}
}
