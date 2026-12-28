package tui

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/bluespada/butil"
	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/components/completion"
)

const skillsTimeout = 5 * time.Second

// skillMatch is one fuzzy-ranked skill candidate.
type skillMatch struct {
	item  completion.Item
	score int
}

// skillSource adapts the cached skills to a completion source. A non-empty
// query fuzzy-matches the skill name and description with butil, so free text
// such as "me" finds teach-me; results stay in score order.
func skillSource(skills *ranch.Store[[]completion.Item]) completion.Source {
	return completion.NewRankedFunc(completion.SigilSkill, func(text string) []completion.Item {
		list := skills.Get()
		query := strings.TrimSpace(strings.TrimPrefix(text, "$"))
		if query == "" {
			return list
		}
		q, err := butil.CompileFuzzy(query, true)
		if err != nil {
			return nil
		}
		matches := make([]skillMatch, 0, len(list))
		for _, item := range list {
			subject := strings.TrimPrefix(item.Value, "$")
			if item.Detail != "" {
				subject += " " + item.Detail
			}
			if score, ok := q.ScoreMatch([]byte(subject)); ok {
				matches = append(matches, skillMatch{item: item, score: score})
			}
		}
		sort.SliceStable(matches, func(i, j int) bool {
			if matches[i].score != matches[j].score {
				return matches[i].score > matches[j].score
			}
			return matches[i].item.Value < matches[j].item.Value
		})
		out := make([]completion.Item, len(matches))
		for i, match := range matches {
			out[i] = match.item
		}
		return out
	})
}

// refreshSkills fetches the session's invocable skills over the unary Actions
// RPC and fills the completion cache. A result for a session the screen
// already left is dropped, and a failed fetch keeps the last cache: reconnect
// retries on attach.
func (a *App) refreshSkills(sessionID string) {
	if sessionID == "" {
		return
	}
	go func() {
		client := a.currentClient()
		if client == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), skillsTimeout)
		defer cancel()
		list, err := client.Skills(ctx, sessionID)
		if err != nil {
			return
		}
		if a.sessionID() != sessionID {
			return
		}
		items := make([]completion.Item, 0, len(list))
		for _, skill := range list {
			items = append(items, completion.Item{Value: "$" + skill.Name, Detail: skill.Description})
		}
		a.skills.Set(items)
	}()
}

// clearSkills drops the cache when the screen moves to another agent.
func (a *App) clearSkills() {
	a.skills.Set(nil)
}
