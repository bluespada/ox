// Package loading renders the loading indicator while a turn or compaction
// runs: one row of spinner, status text, phase, turn token counts, and
// elapsed time. The status text shrinks and ellipsizes when the row is narrow.
package loading

import (
	"time"
	"unicode"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/element"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/state"
	"github.com/bluespada/ox/internal/util/format"
)

// Component draws the loading indicator while a turn or compaction runs, and
// an empty row otherwise so the layout does not jump.
type Component struct {
	Store *state.Store

	// activeAt is when the indicator started pulsing: TurnStart for a turn,
	// the moment compaction started otherwise. A standalone compaction never
	// sets TurnStart, so without it the spinner had no clock to advance on.
	// It lives on the component, owned by the render goroutine, and resets
	// once nothing is busy.
	activeAt time.Time
}

// pulseMs is how often the spinner glyph and elapsed seconds advance. The
// indicator is a one-shot Tick per pulse, so the frame clock goes idle between
// pulses instead of drawing at MaxFPS for the whole turn.
const pulseMs = 120

// pulseEvery is the pulse interval as a Duration.
const pulseEvery = pulseMs * time.Millisecond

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
		c.activeAt = time.Time{}
		return nil
	}
	colors := uikit.UseColors()
	// TurnStart is read without a dependency: it changes only alongside busy,
	// which the snapshot already tracks, and a time.Time selection would be
	// volatile and draw every frame. Compaction never sets it, so a busy
	// indicator without it starts its pulse here.
	started := c.Store.Get().Status.TurnStart
	if started.IsZero() {
		if c.activeAt.IsZero() {
			c.activeAt = now()
		}
		started = c.activeAt
	}
	return pulse{snap: snap, started: started, colors: colors}
}

// pulse draws the indicator at the current time and asks the engine for one
// more frame pulseMs later. It never marks the animation clock active, so the
// frame loop sleeps between pulses instead of redrawing at MaxFPS for the
// whole turn.
type pulse struct {
	snap    snapshot
	started time.Time
	colors  uikit.Colors
}

// now is the wall clock a pulse reads, replaceable in tests.
var now = time.Now

// Measure implements ranch.Element: the row at the current time.
func (p pulse) Measure(c ranch.Constraints) ranch.Size {
	return tree(p.snap, p.elapsed(), p.colors).Measure(c)
}

// Paint implements ranch.Element: draw the row and schedule the next pulse.
func (p pulse) Paint(ptr *ranch.Painter) {
	nowTime := now()
	if !p.started.IsZero() {
		next := nowTime.Truncate(pulseEvery).Add(pulseEvery)
		element.RequestFrameAt(ptr, next)
	}
	row := tree(p.snap, p.elapsed(), p.colors)
	ptr.Child(row, ranch.Rect{Width: ptr.Size().Width, Height: ptr.Size().Height})
}

// elapsed reports the time since TurnStart, or zero when the turn never set
// one.
func (p pulse) elapsed() time.Duration {
	if p.started.IsZero() {
		return 0
	}
	return max(now().Sub(p.started), 0)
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
		ranch.Text{Style: ranch.TextStyle{Color: colors.Accent}, Child: spinnerGlyph(elapsed)},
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

// spinnerFrames is one braille pass; the glyph advances once per pulse, so the
// indicator steps instead of running an always-active animation.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// spinnerGlyph returns the frame for the elapsed time, advancing one glyph per
// pulse.
func spinnerGlyph(elapsed time.Duration) string {
	index := int(elapsed/(pulseMs*time.Millisecond)) % len(spinnerFrames)
	if index < 0 {
		index = 0
	}
	return spinnerFrames[index]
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
