// Package loading renders the loading indicator while a turn or compaction
// runs: one row of spinner, status text, phase, turn token counts, and
// elapsed time. The status text shrinks and ellipsizes when the row is narrow.
package loading

import (
	"sync"
	"time"
	"unicode"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/state"
	"github.com/bluespada/ox/internal/util/format"
)

// Component draws the loading indicator while a turn or compaction runs and
// hides itself otherwise. The spinner and the elapsed clock are separate
// retained widgets, so a one-second refresh never rebuilds the whole row.
type Component struct {
	Store *state.Store

	// activeAt is when the indicator started: TurnStart for a turn, the moment
	// compaction started otherwise. A standalone compaction never sets
	// TurnStart, so without it the indicator had no clock to advance on. It
	// lives on the component, owned by the render goroutine, and resets once
	// nothing is busy.
	activeAt time.Time

	spinner spinnerWidget
	elapsed *elapsedWidget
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
		c.activeAt = time.Time{}
		if c.elapsed != nil {
			c.elapsed.stop()
		}
		return nil
	}
	colors := uikit.UseColors()
	// TurnStart is read without a dependency: it changes only alongside busy,
	// which the snapshot already tracks, and a time.Time selection would be
	// volatile and draw every frame. Compaction never sets it, so a busy
	// indicator without it starts its clock here.
	started := c.Store.Get().Status.TurnStart
	if started.IsZero() {
		if c.activeAt.IsZero() {
			c.activeAt = time.Now()
		}
		started = c.activeAt
	}
	if c.elapsed == nil {
		c.elapsed = newElapsedWidget()
	}
	c.elapsed.start(started)
	return c.row(snap, colors)
}

// row lays out one row: spinner, status text, then tokens in, tokens out,
// and the elapsed widget in parentheses.
func (c *Component) row(snap snapshot, colors uikit.Colors) ranch.Element {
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
	children := []ranch.Element{
		ranch.Mount(&c.spinner),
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
	if len(figures) > 0 || c.elapsed != nil {
		inside := append([]ranch.Element{}, figures...)
		if c.elapsed != nil {
			inside = append(inside, ranch.Mount(c.elapsed))
		}
		children = append(children, ranch.Box{
			Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow},
			Children: []ranch.Element{
				text("(", colors.Muted),
				ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1}, Children: inside},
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

// spinnerWidget draws the kit spinner. Its retained scope keeps the element
// alive across loading restores; the kit's Animate owns the glyph clock.
type spinnerWidget struct{}

// Render implements ranch.Component.
func (s *spinnerWidget) Render() ranch.Element {
	return components.Spinner{Style: uikit.UseColors().StreamStyle()}
}

// elapsedWidget ticks once per second into its own store, so only this small
// scope rebuilds on each second instead of the whole indicator row.
type elapsedWidget struct {
	seconds *ranch.Store[int]

	mu      sync.Mutex
	stopC   chan struct{}
	started time.Time
}

func newElapsedWidget() *elapsedWidget {
	return &elapsedWidget{seconds: ranch.NewStore(0)}
}

// start begins a one-second ticker for started, replacing any previous clock.
func (w *elapsedWidget) start(started time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopC != nil && w.started.Equal(started) {
		return
	}
	if w.stopC != nil {
		close(w.stopC)
	}
	stop := make(chan struct{})
	w.stopC = stop
	w.started = started
	w.seconds.Set(int(time.Since(started) / time.Second))
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				w.seconds.Set(int(time.Since(started) / time.Second))
			}
		}
	}()
}

// stop ends the ticker when the indicator hides.
func (w *elapsedWidget) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopC != nil {
		close(w.stopC)
		w.stopC = nil
		w.started = time.Time{}
	}
}

// Render implements ranch.Component.
func (w *elapsedWidget) Render() ranch.Element {
	seconds := ranch.Use(w.seconds, func(seconds *int) int { return *seconds })
	if seconds <= 0 {
		return ranch.Box{}
	}
	return text(format.Duration(time.Duration(seconds)*time.Second), uikit.UseColors().Muted)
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
