// Package native registers the built-in TUI components with a registry.
package native

import (
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/features/completion"
	"github.com/bluespada/ox/internal/tui/features/composer"
	"github.com/bluespada/ox/internal/tui/features/loading"
	"github.com/bluespada/ox/internal/tui/features/queue"
	"github.com/bluespada/ox/internal/tui/features/sessions"
	"github.com/bluespada/ox/internal/tui/features/statusline"
	"github.com/bluespada/ox/internal/tui/features/transcript"
	"github.com/bluespada/ox/internal/tui/registry"
)

// Register adds the built-in components to their shell slots.
func Register(r *registry.Registry) error {
	entries := []registry.Entry{
		{
			Name: "transcript",
			Slot: registry.SlotTranscript,
			Build: func(deps registry.Deps) ranch.Component {
				return transcript.New(deps.Store, deps.Chrome)
			},
		},
		{
			Name: "loading",
			Slot: registry.SlotLoading,
			Build: func(deps registry.Deps) ranch.Component {
				return &loading.Component{Store: deps.Store}
			},
		},
		{
			Name: "composer",
			Slot: registry.SlotComposer,
			Build: func(deps registry.Deps) ranch.Component {
				// Built after the picker's handlers below, so it can route
				// keys to the picker and reload its rows on draft edits.
				return &composer.Component{
					Store:         deps.Store,
					Sources:       deps.Complete,
					OnSubmit:      deps.Submit,
					OnFlush:       deps.Flush,
					OnCancel:      deps.Cancel,
					OnQuit:        deps.Quit,
					OnModalKey:    func(key ranch.Key) bool { return sessions.HandleKey(deps.Store, deps.Sessions, deps.OnResume, key) },
					OnDraftChange: func(string) { sessions.Reload(deps.Store, deps.Sessions) },
				}
			},
		},
		{
			Name: "completion",
			Slot: registry.SlotCompletion,
			Build: func(deps registry.Deps) ranch.Component {
				return &completion.Component{Store: deps.Store}
			},
		},
		{
			Name:  "sessions",
			Slot:  registry.SlotCompletion,
			Order: 1,
			Build: func(deps registry.Deps) ranch.Component {
				return &sessions.Component{Store: deps.Store, Sessions: deps.Sessions, OnResume: deps.OnResume}
			},
		},
		{
			Name:  "queue",
			Slot:  registry.SlotWidget,
			Order: -1,
			Build: func(deps registry.Deps) ranch.Component {
				return &queue.Component{Store: deps.Store}
			},
		},
		{
			Name: "statusline",
			Slot: registry.SlotFooter,
			Build: func(deps registry.Deps) ranch.Component {
				return &statusline.Component{Store: deps.Store, CWD: deps.CWD, Home: deps.Home}
			},
		},
	}
	for _, entry := range entries {
		if err := r.Register(entry); err != nil {
			return err
		}
	}
	return nil
}
