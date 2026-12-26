// Package loading renders the loading indicator while a turn or compaction
// runs: one row of spinner, status text, phase, turn token counts, and
// elapsed time. The status text shrinks and ellipsizes when the row is narrow.
package loading

import (
	"time"
	"unicode"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/state"
	"github.com/bluespada/ox/internal/util/format"
)

// Component draws the loading indicator while a turn or compaction runs, and
// an empty row otherwise so the layout does not jump.
type Component struct {
	Store *state.Store
}

// snapshot is one frame's inputs, selected out of the store. Every field is
// comparable, so a store change that touches no field of the snapshot lets
// ranch skip the frame. started is kept outside the snapshot because time.Time
// has unexported fields and would make the selection volatile.
type snapshot struct {
	busy       bool
	compacting bool
	activity   string
	tokensIn   int
	tokensOut  int
	reasoning  bool
}

// Render implements ranch.Component.
func (c *Component) Render() ranch.Element {
	snap := ranch.Use(c.Store, func(s *state.State) snapshot {
		return snapshot{
			busy:       s.Status.Busy || s.Status.Compacting,
			compacting: s.Status.Compacting,
			activity:   s.Status.Activity,
			tokensIn:   s.Status.TurnInput,
			tokensOut:  s.Status.TurnOutput,
			reasoning:  s.Status.Reasoning,
		}
	})
	if !snap.busy {
		return nil
	}
	colors := uikit.UseColors()
	// TurnStart is read without a dependency: it changes only alongside busy,
	// which the snapshot already tracks, and a time.Time selection would be
	// volatile and draw every frame.
	started := c.Store.Get().Status.TurnStart
	if started.IsZero() {
		return tree(snap, 0, colors)
	}
	return &components.Tick{Start: started, Build: func(tMs int) ranch.Element {
		return tree(snap, time.Duration(tMs)*time.Millisecond, colors)
	}}
}

// tree lays out one row: spinner, status text, then tokens in, tokens out,
// and elapsed time in parentheses.
func tree(snap snapshot, elapsed time.Duration, colors uikit.Colors) ranch.Element {
	label := snap.activity
	if label == "" {
		label = phase(snap)
	}
	label = capitalize(label)
	var figures []ranch.Element
	if snap.tokensIn > 0 {
		figures = append(figures, text("↓ "+format.Tokens(snap.tokensIn), colors.Muted))
	}
	if snap.tokensOut > 0 {
		figures = append(figures, text("↑ "+format.Tokens(snap.tokensOut), colors.Muted))
	}
	if elapsed > 0 {
		figures = append(figures, text(format.Duration(elapsed), colors.Muted))
	}
	children := []ranch.Element{
		components.Spinner{Style: colors.StreamStyle()},
		ranch.Box{
			Style: ranch.BoxStyle{
				Flex:   ranch.StyleFlexRow,
				Shrink: 1,
			},
			Children: []ranch.Element{ranch.Text{
				Style: ranch.TextStyle{
					Color: colors.Foreground,
					Wrap:  ranch.WrapStyle{Overflow: ranch.TextOverflowEllipsis},
				},
				Child: label,
			}},
		},
	}
	if len(figures) > 0 {
		children = append(children, ranch.Box{
			Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow},
			Children: []ranch.Element{
				text("(", colors.Muted),
				ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1}, Children: figures},
				text(")", colors.Muted),
			},
		})
	}
	return ranch.Box{
		Style: ranch.BoxStyle{
			Flex:   ranch.StyleFlexRow,
			Gap:    1,
			Margin: ranch.Padding{Top: 1, Bottom: 1},
		},
		Children: children,
	}
}

// phase is the status text when no tool reports activity: Compacting while
// a compaction runs, Thinking while the model streams hidden reasoning, and
// Working otherwise.
func phase(snap snapshot) string {
	switch {
	case snap.compacting:
		return "Compacting"
	case snap.reasoning:
		return "Thinking"
	default:
		return "Working"
	}
}

// capitalize uppercases the first rune so tool names and self-reported
// statuses read like the built-in labels.
func capitalize(s string) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return s
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func text(s string, color ranch.Color) ranch.Element {
	return ranch.Text{Style: ranch.TextStyle{Color: color}, Child: s}
}
