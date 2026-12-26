package transcript

import (
	"time"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/element"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/state"
)

// toolPulse draws a pending tool row on the frame clock, advancing its glyph
// from the measured wall time since the call started. It schedules one frame
// per pulse boundary instead of holding the animation clock at MaxFPS, and it
// stops when the entry settles and the row is replaced.
type toolPulse struct {
	Entry   state.Entry
	Colors  uikit.Colors
	Started time.Time
}

// Measure implements ranch.Element: the row at the current time.
func (p toolPulse) Measure(c ranch.Constraints) ranch.Size {
	return p.row(time.Now()).Measure(c)
}

// Paint implements ranch.Element: draw the row and schedule the next pulse.
func (p toolPulse) Paint(ptr *ranch.Painter) {
	now := time.Now()
	phase := pulsePeriodMs * time.Millisecond
	next := now.Truncate(phase).Add(phase)
	element.RequestFrameAt(ptr, next)
	row := p.row(now)
	ptr.Child(row, ranch.Rect{Width: ptr.Size().Width, Height: ptr.Size().Height})
}

func (p toolPulse) row(now time.Time) ranch.Element {
	since := int(max(now.Sub(p.Started), 0) / time.Millisecond)
	return Tool{Entry: p.Entry, Colors: p.Colors, Animate: true, SinceMs: since}.Render()
}
