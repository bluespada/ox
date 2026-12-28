package tui

import (
	"context"
	"strings"
	"time"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/mention"
	"github.com/bluespada/ox/internal/tui/components/completion"
)

const (
	// mentionDebounce is how long the @mention token must rest before the
	// server search runs, so typing a path does not fire one walk per key.
	mentionDebounce = 120 * time.Millisecond
	mentionTimeout  = 5 * time.Second
)

// mentionState is the latest @mention search result and the query it answers.
// While a newer query is debouncing, the source keeps the previous items so the
// menu stays open instead of flickering shut between keystrokes.
type mentionState struct {
	Query string
	Items []completion.Item
	Ready bool
}

// mentionSource adapts the cached @mention search result to a completion
// source. The server fuzzy-searches paths with butil and returns them ranked, so
// the source does no filtering of its own. While a refined query in the same
// directory is debouncing the previous listing stays visible; a query that
// entered another directory hides it until that directory's listing arrives.
func mentionSource(mentions *ranch.Store[mentionState]) completion.Source {
	return completion.NewRankedFunc(completion.SigilMention, func(text string) []completion.Item {
		state := mentions.Get()
		if !state.Ready {
			return nil
		}
		if state.Query != text && dirPrefix(state.Query) != dirPrefix(text) {
			return nil
		}
		return state.Items
	})
}

// dirPrefix is the directory part of an @mention query including its trailing
// slash, or "" when the query has no slash.
func dirPrefix(query string) string {
	if i := strings.LastIndex(query, "/"); i >= 0 {
		return query[:i+1]
	}
	return ""
}

// requestMentions debounces an @mention search and asks the server for files
// matching the token. A newer token supersedes the pending one, so only the
// latest query after the rest window reaches the RPC.
func (a *App) requestMentions(query string) {
	query = strings.TrimPrefix(query, "@")
	state := a.mentions.Get()
	if state.Ready && state.Query == query {
		return
	}
	sessionID := a.sessionID()
	if sessionID == "" {
		return
	}
	seq := a.mentionSeq.Add(1)
	go func() {
		timer := time.NewTimer(mentionDebounce)
		defer timer.Stop()
		<-timer.C
		if a.mentionSeq.Load() != seq {
			return
		}
		client := a.currentClient()
		if client == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), mentionTimeout)
		defer cancel()
		files, err := client.Mentions(ctx, sessionID, query, mention.DefaultLimit)
		if a.mentionSeq.Load() != seq || a.sessionID() != sessionID {
			return
		}
		if err != nil {
			a.mentions.Set(mentionState{Query: query, Ready: true})
			return
		}
		current, ok := completion.Detect(a.Composer.Draft(), a.Composer.Cursor())
		if !ok || current.Sigil != completion.SigilMention || current.Text != query {
			return
		}
		items := make([]completion.Item, 0, len(files))
		for _, file := range files {
			items = append(items, completion.Item{Value: "@" + file.Path})
		}
		a.mentions.Set(mentionState{Query: query, Items: items, Ready: true})
	}()
}

// clearMentions forgets the cache and cancels a pending search when the token
// leaves the mention sigil or the screen moves to another agent.
func (a *App) clearMentions() {
	a.mentionSeq.Add(1)
	if a.mentions.Get().Ready {
		a.mentions.Set(mentionState{})
	}
}
