// Package indicators renders the live turn indicator: a spinner, the phase
// status, and the token and elapsed counters. The state lives in the TUI's
// global indicator store; this package consumes it and exposes the updates the
// event stream and ticker call.
package indicators

import (
	"fmt"
	"strconv"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// now returns the clock the elapsed time is read from; tests replace it.
var now = time.Now

// Start resets the indicator for a new turn: active, working, the turn's
// usage zeroed, and the elapsed clock starting now.
func Start() {
	tuistate.Indicator.Set(tuistate.IndicatorState{
		Active:    true,
		Status:    tuistate.StatusWorking,
		StartedMs: now().UnixMilli(),
	})
	tuistate.Usage.Update(func(s *protocol.UsageState) { s.Turn = protocol.Usage{} })
}

// SetStatus replaces the status label while a turn is active.
func SetStatus(status string) {
	tuistate.Indicator.Update(func(s *tuistate.IndicatorState) {
		if s.Active {
			s.Status = status
		}
	})
}

// Restore shows an in-progress turn from a server snapshot: active with its
// status and start time, so the app ticker advances the elapsed field from
// that start like any running turn. An empty status shows Working.
func Restore(status string, startedMs int64) {
	if status == "" {
		status = tuistate.StatusWorking
	}
	tuistate.Indicator.Set(tuistate.IndicatorState{
		Active:    true,
		Status:    status,
		StartedMs: startedMs,
	})
}

// StartCompaction shows the compaction indicator: the warning-colored spinner
// with the compaction status and the elapsed clock, no token counters. The
// indicator stops with Stop like a turn.
func StartCompaction(reason string) {
	status := tuistate.StatusCompacting
	if reason == tuistate.CompactionThreshold {
		status = "auto-compacting"
	}
	tuistate.Indicator.Set(tuistate.IndicatorState{
		Active:    true,
		Kind:      tuistate.IndicatorCompaction,
		Status:    status,
		StartedMs: now().UnixMilli(),
	})
}

// Reconnect shows the client redialing the daemon while the watcher
// backs off between attempts. It never zeroes turn usage; StopReconnect
// clears only a reconnect-owned row.
func Reconnect() {
	tuistate.Indicator.Set(tuistate.IndicatorState{
		Active:    true,
		Kind:      tuistate.IndicatorReconnect,
		Status:    tuistate.StatusReconnect,
		StartedMs: now().UnixMilli(),
	})
}

// StopReconnect clears the indicator only when a reconnect owns it, so a
// successful redial never takes down a running turn's indicator.
func StopReconnect() {
	tuistate.Indicator.Update(func(s *tuistate.IndicatorState) {
		if s.Kind != tuistate.IndicatorReconnect {
			return
		}
		*s = tuistate.IndicatorState{}
		tuistate.Usage.Update(func(u *protocol.UsageState) { u.Turn = protocol.Usage{} })
	})
}

// RestoreCompaction shows a compaction from a server snapshot: the same
// warning spinner and status a live CompactionStart event would build.
func RestoreCompaction(reason string, startedMs int64) {
	status := tuistate.StatusCompacting
	if reason == tuistate.CompactionThreshold {
		status = "auto-compacting"
	}
	tuistate.Indicator.Set(tuistate.IndicatorState{
		Active:    true,
		Kind:      tuistate.IndicatorCompaction,
		Status:    status,
		StartedMs: startedMs,
	})
}

// Stop hides the indicator at the end of a turn.
func Stop() {
	tuistate.Indicator.Set(tuistate.IndicatorState{})
	tuistate.Usage.Update(func(s *protocol.UsageState) { s.Turn = protocol.Usage{} })
}

// StopCompaction clears the indicator only when a compaction owns it, so a
// compaction event can never take down a running turn's indicator.
func StopCompaction() {
	tuistate.Indicator.Update(func(s *tuistate.IndicatorState) {
		if s.Kind != tuistate.IndicatorCompaction {
			return
		}
		*s = tuistate.IndicatorState{}
	})
}

// Tick advances the elapsed field from the turn start and the wall clock. The
// app ticker calls it once per second, off the render path, so Render only
// formats stored state and never reads the clock. The elapsed time is derived
// inside the update from the state's own start time, so a turn start landing
// between the idle check and the update cannot inherit the previous turn's
// elapsed value.
func Tick() {
	if state := tuistate.Indicator.Get(); !state.Active || state.StartedMs == 0 {
		return
	}
	tuistate.Indicator.Update(func(s *tuistate.IndicatorState) {
		if !s.Active || s.StartedMs == 0 {
			return
		}
		elapsed := now().Sub(time.UnixMilli(s.StartedMs))
		if elapsed < 0 {
			elapsed = 0
		}
		s.ElapsedMs = elapsed.Milliseconds()
	})
}

// Component draws the indicator row from the global indicator store while a
// turn is active. Mount it through a retained scope: its status, usage, and
// per-second elapsed updates redraw only the indicator, not the parent screen.
type Component struct{}

// New returns the turn indicator.
func New() *Component { return &Component{} }

// Render implements ranch.Component. It only formats the stored state: the
// elapsed field is advanced by Tick from the app ticker.
func (c *Component) Render() ranch.Element {
	active := ranch.Use(tuistate.Indicator, func(s *tuistate.IndicatorState) bool { return s.Active })
	if !active {
		return nil
	}
	status := ranch.Use(tuistate.Indicator, func(s *tuistate.IndicatorState) string { return s.Status })
	input := ranch.Use(tuistate.Usage, func(s *protocol.UsageState) int { return s.Turn.Input })
	output := ranch.Use(tuistate.Usage, func(s *protocol.UsageState) int { return s.Turn.Output })
	elapsedMs := ranch.Use(tuistate.Indicator, func(s *tuistate.IndicatorState) int64 { return s.ElapsedMs })
	colors := uikit.UseColors()

	elapsed := time.Duration(elapsedMs) * time.Millisecond
	kind := ranch.Use(tuistate.Indicator, func(s *tuistate.IndicatorState) tuistate.IndicatorKind { return s.Kind })
	spinner := spinnerStyle(colors, kind)
	statusColor := colors.Accent
	tail := counters(input, output, elapsed)
	if kind == tuistate.IndicatorCompaction || kind == tuistate.IndicatorReconnect {
		statusColor = colors.Warning
		tail = "(" + elapsedLabel(elapsed) + ")"
	}
	_ = spinner
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: []ranch.Element{
			components.Spinner{Style: spinner},
			ranch.Box{
				Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Shrink: 1},
				Children: []ranch.Element{
					ranch.Text{
						Style: ranch.TextStyle{
							Color: statusColor,
							Wrap:  ranch.WrapStyle{Overflow: ranch.TextOverflowEllipsis, MaxLine: 1},
						},
						Child: Capitalize(status),
					},
				},
			},
			ranch.Text{Style: ranch.TextStyle{Color: colors.Muted}, Child: tail},
		},
	}
}

// spinnerStyle returns the spinner palette for the indicator kind: the normal
// stream palette for a turn, the warning bar for a compaction.
func spinnerStyle(colors uikit.Colors, kind tuistate.IndicatorKind) components.TextStyle {
	style := colors.StreamStyle()
	if kind == tuistate.IndicatorCompaction || kind == tuistate.IndicatorReconnect {
		style.Bar = colors.Warning
		style.Muted = colors.Warning
	}
	return style
}

// Capitalize upper-cases the first rune of text and leaves the rest as is.
func Capitalize(text string) string {
	if text == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(r)) + text[size:]
}

// counters formats the token and elapsed column, such as "↑1.2k ↓340 12s".
func counters(input, output int, elapsed time.Duration) string {
	return fmt.Sprintf("(↑%s ↓%s %s)", compact(input), compact(output), elapsedLabel(elapsed))
}

// compact formats a token count as a short number: 340 stays, 1200 becomes
// 1.2k, and 2_000_000 becomes 2M.
func compact(n int) string {
	if n < 0 {
		n = 0
	}
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 1_000_000:
		return scaled(float64(n)/1000, "k")
	default:
		return scaled(float64(n)/1_000_000, "M")
	}
}

func scaled(value float64, suffix string) string {
	if value == float64(int64(value)) {
		return strconv.FormatInt(int64(value), 10) + suffix
	}
	return fmt.Sprintf("%.1f%s", value, suffix)
}

// elapsedLabel formats a duration as seconds, minutes, or hours: "12s",
// "1m05s", "2h03m".
func elapsedLabel(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	secs := int(d / time.Second)
	switch {
	case secs < 60:
		return fmt.Sprintf("%ds", secs)
	case secs < 3600:
		return fmt.Sprintf("%dm%02ds", secs/60, secs%60)
	default:
		return fmt.Sprintf("%dh%02dm", secs/3600, (secs%3600)/60)
	}
}
