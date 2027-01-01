package tui

import (
	"context"
	"time"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/tui/components/completion"
	tuistate "github.com/bluespada/ox/internal/tui/state"
	"github.com/bluespada/ox/internal/util/fuzzy"
)

const modelsTimeout = 5 * time.Second

// effortState is the effort levels the server answered for one model ref.
type effortState struct {
	Model  string
	Levels []string
}

// modelArgSource adapts the model and effort caches to the argument slot
// after /model and /effort. The screen never reads configuration itself: both
// lists come from the Models action, so the daemon and the embedded run answer
// the same way. The typed text fuzzy-matches the value and its detail, with
// the value weighted higher and the score order kept.
func modelArgSource(models *ranch.Store[[]protocol.ModelInfo], efforts *ranch.Store[effortState]) completion.Source {
	return completion.NewRankedArgFunc(completion.SigilArg, func(query completion.Query) []completion.Item {
		var items []completion.Item
		switch query.Command {
		case "/model":
			for _, info := range models.Get() {
				items = append(items, completion.Item{Value: info.Ref, Detail: info.Name})
			}
		case "/effort":
			for _, level := range efforts.Get().Levels {
				items = append(items, completion.Item{Value: level})
			}
		case "/mcp":
			if query.Sub == "" {
				items = append(items, completion.Item{Value: "reconnect", Detail: "redial one server"}, completion.Item{Value: "sign-in", Detail: "browser OAuth for one server"}, completion.Item{Value: "remove", Detail: "delete one server"}, completion.Item{Value: "add", Detail: "add a server"})
			} else if query.Sub == "reconnect" || query.Sub == "sign-in" || query.Sub == "remove" {
				for _, srv := range tuistate.MCP.Get().All {
					items = append(items, completion.Item{Value: srv.Name, Detail: serverDetail(srv)})
				}
			} else {
				return nil
			}
		default:
			return nil
		}
		return fuzzy.Rank(items, query.Text, func(item completion.Item) []fuzzy.Field {
			return []fuzzy.Field{{Text: item.Value, Weight: 2}, {Text: item.Detail, Weight: 1}}
		})
	})
}

// refreshModels fetches the configured models from the server and fills the
// completion cache. A result for a session the screen already left is dropped,
// and a failed fetch keeps the last cache: reconnect retries on attach.
func (a *App) refreshModels(sessionID string) {
	if sessionID == "" {
		return
	}
	go func() {
		client := a.currentClient()
		if client == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), modelsTimeout)
		defer cancel()
		list, err := client.Models(ctx, sessionID, "")
		if err != nil {
			return
		}
		if a.sessionID() != sessionID {
			return
		}
		a.models.Set(list)
		a.syncContextWindow()
	}()
}

// syncContextWindow writes the selected model's context window into the usage
// store so the statusline shows it before any turn reports usage. An unknown
// model or a zero window leaves the stored value alone.
func (a *App) syncContextWindow() {
	model := tuistate.UI.Get().Model
	if model == "" {
		return
	}
	for _, info := range a.models.Get() {
		if info.Ref == model && info.MaxContext > 0 {
			tuistate.Usage.Update(func(s *protocol.UsageState) { s.ContextWindow = info.MaxContext })
			return
		}
	}
}

// requestEfforts asks the server which effort levels the currently selected
// model offers, so /effort completes only those levels. An empty model or a
// request that matches the cached one is skipped.
func (a *App) requestEfforts() {
	model := tuistate.UI.Get().Model
	state := a.efforts.Get()
	if model == "" {
		if len(state.Levels) > 0 {
			a.efforts.Set(effortState{})
		}
		return
	}
	if state.Model == model {
		return
	}
	sessionID := a.sessionID()
	if sessionID == "" {
		return
	}
	seq := a.effortSeq.Add(1)
	go func() {
		client := a.currentClient()
		if client == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), modelsTimeout)
		defer cancel()
		list, err := client.Models(ctx, sessionID, model)
		if err != nil || a.effortSeq.Load() != seq || a.sessionID() != sessionID {
			return
		}
		levels := protocol.EffortLevels
		for _, info := range list {
			if info.Ref == model {
				levels = info.Efforts
				break
			}
		}
		a.efforts.Set(effortState{Model: model, Levels: append([]string(nil), levels...)})
	}()
}

// clearModels drops the caches when the screen moves to another agent.
func (a *App) clearModels() {
	a.models.Set(nil)
	a.efforts.Set(effortState{})
}
