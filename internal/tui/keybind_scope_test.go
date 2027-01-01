package tui

import (
	"testing"

	"github.com/bluespada/ox/internal/tui/components/completion"
	tuistate "github.com/bluespada/ox/internal/tui/state"
	"github.com/bluespada/ranch"
)

// resetForScopeTest puts every pane closed and restores the stores afterwards.
func resetForScopeTest(t *testing.T) {
	t.Helper()
	view := tuistate.View.Get()
	sessions := tuistate.Sessions.Get()
	mcp := tuistate.MCP.Get()
	completions := tuistate.Completions.Get()
	indicator := tuistate.Indicator.Get()
	t.Cleanup(func() {
		tuistate.View.Set(view)
		tuistate.Sessions.Set(sessions)
		tuistate.MCP.Set(mcp)
		tuistate.Completions.Set(completions)
		tuistate.Indicator.Set(indicator)
	})
	tuistate.View.Set(tuistate.ViewState{})
	tuistate.Sessions.Set(tuistate.SessionsState{})
	tuistate.MCP.Set(tuistate.MCPState{})
	tuistate.Completions.Set(completion.State{})
	tuistate.Indicator.Set(tuistate.IndicatorState{})
}

// The scope stack puts the narrowest open pane in front of global, and a modal
// pane replaces the stack entirely.
func TestShouldResolveTheScopeStackInnermostFirst(t *testing.T) {
	cases := []struct {
		name   string
		open   func()
		scopes []keyScope
		modal  bool
	}{
		{
			name:   "nothing open is global only",
			open:   func() {},
			scopes: []keyScope{scopeGlobal},
			modal:  false,
		},
		{
			name: "completion popup is a non-modal scope over global",
			open: func() {
				tuistate.Completions.Set(completion.State{Open: true})
			},
			scopes: []keyScope{scopeCompletion, scopeGlobal},
			modal:  false,
		},
		{
			name: "resume picker is a modal scope",
			open: func() {
				tuistate.Sessions.Set(tuistate.SessionsState{Open: true})
			},
			scopes: []keyScope{scopeResume},
			modal:  true,
		},
		{
			name: "mcp picker is a modal scope and outranks the others",
			open: func() {
				tuistate.MCP.Set(tuistate.MCPState{Open: true})
				tuistate.Sessions.Set(tuistate.SessionsState{Open: true})
			},
			scopes: []keyScope{scopeMCP},
			modal:  true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetForScopeTest(t)
			tc.open()
			app := NewTUI(&Options{})
			got, modal := activeScopes(app)
			if len(got) != len(tc.scopes) {
				t.Fatalf("scopes = %v, want %v", got, tc.scopes)
			}
			for i := range got {
				if got[i] != tc.scopes[i] {
					t.Fatalf("scopes = %v, want %v", got, tc.scopes)
				}
			}
			if modal != tc.modal {
				t.Fatalf("modal = %v, want %v", modal, tc.modal)
			}
		})
	}
}

// A binding only answers from its own scope: the Esc bound to the resume picker
// is unreachable while only the completion popup is open.
func TestShouldNotFireABindingFromAnInactiveScope(t *testing.T) {
	resetForScopeTest(t)
	tuistate.Completions.Set(completion.State{Open: true})
	app := NewTUI(&Options{})
	scopes, _ := activeScopes(app)
	found, ok := keybinds.lookup(app, scopes, ranch.Key{Code: ranch.KeyEsc})
	if !ok {
		t.Fatal("Esc did not resolve to the completion scope binding")
	}
	if found.scope != scopeCompletion {
		t.Fatalf("Esc resolved to scope %d, want the completion scope %d", found.scope, scopeCompletion)
	}
	for _, b := range keybinds {
		if b.scope == scopeResume && b.chord.matches(ranch.Key{Code: ranch.KeyEsc}) {
			for _, s := range scopes {
				if s == scopeResume {
					t.Fatal("scopeResume is in the stack while only the completion menu is open")
				}
			}
		}
	}
}

// A modal pane swallows a key its own keymap does not bind; a popup scope does
// not, so typing still reaches the composer.
func TestShouldSwallowUnboundKeysOnlyInAModalScope(t *testing.T) {
	resetForScopeTest(t)
	app := NewTUI(&Options{})
	app.Composer.Replace(0, 0, "keep")

	tuistate.Completions.Set(completion.State{Open: true})
	if app.handleKey(ranch.Key{Code: 'x'}) {
		t.Fatal("popup scope swallowed a letter key, want it to reach the input")
	}

	tuistate.Completions.Set(completion.State{})
	tuistate.Sessions.Set(tuistate.SessionsState{Open: true})
	if !app.handleKey(ranch.Key{Code: 'x'}) {
		t.Fatal("modal scope let a letter key through, want it swallowed")
	}
}
