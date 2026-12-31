package agent

import (
	"context"
	"io"
	"time"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/protocol"
)

// TurnSetupDeps supplies what NewTurnSetup needs from the caller's wiring:
// where to load config, how to build the provider stream, how to borrow the
// codemode tool, and how to render the system prompt. All hooks are required
// except Prompt, which the system override replaces.
type TurnSetupDeps struct {
	CWD            string
	Sessions       *SessionManager
	SystemOverride string
	Load           func(cwd string) (*config.Snapshot, error)
	Select         func(snapshot *config.Snapshot, ref, effort string) (config.Selection, error)
	NewStream      func(sel config.Selection) (StreamFunc, error)
	Borrow         func(ctx context.Context, out io.Writer) (ModelTool, func(), error)
	Prompt         func(sel *config.Selection, shell string, now time.Time) string
}

// NewTurnSetup resolves each turn's model, effort, system prompt, provider
// stream, and cost. The session's saved selection wins when set; otherwise
// config defaults apply. Config is reloaded every turn (cached by mtime in
// config.Load), so edits land on the next turn. A system override marks a
// helper agent such as the compaction summarizer, which runs without tools.
func NewTurnSetup(deps TurnSetupDeps) func() (TurnSetup, error) {
	return func() (TurnSetup, error) {
		snapshot, err := deps.Load(deps.CWD)
		if err != nil {
			return TurnSetup{}, err
		}
		current := deps.Sessions.Selection()
		sel, err := deps.Select(snapshot, current.Model, current.Effort)
		if err != nil {
			return TurnSetup{}, err
		}
		stream, err := deps.NewStream(sel)
		if err != nil {
			return TurnSetup{}, err
		}
		var borrow func(ctx context.Context, out io.Writer) (ModelTool, func(), error)
		if deps.SystemOverride == "" {
			borrow = deps.Borrow
		}
		system := deps.SystemOverride
		if system == "" && deps.Prompt != nil {
			system = deps.Prompt(&sel, snapshot.Settings.Shell(), time.Now())
		}
		reasoning := sel.Model.Reasoning != nil && *sel.Model.Reasoning
		return TurnSetup{
			Model: protocol.Model{
				ID:        sel.ModelID,
				Reasoning: reasoning,
				MaxOutput: sel.Model.MaxOutput,
			},
			System:        system,
			Effort:        sel.Effort,
			ContextWindow: sel.Model.MaxContext,
			Stream:        stream,
			Cost: func(usage *protocol.Usage) *protocol.Cost {
				return config.CalculateCost(sel.Model.Cost, usage)
			},
			Borrow: borrow,
		}, nil
	}
}
