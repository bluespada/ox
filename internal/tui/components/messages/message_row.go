package messages

import (
	"math"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch-ui-kit/components"
	"github.com/bluespada/ranch/pkg/element"
)

// prefixFrames is the number of frames in one prefix pulse or shimmer pass.
const prefixFrames = 24

// prefixDurationMs is the duration of one prefix animation pass.
const prefixDurationMs = 1200

// prefixAML is the shimmer highlight color.
var prefixWhite = ranch.RGB(0xFF, 0xFF, 0xFF)

// messageRow lays out one transcript row: an optional prefix glyph, the
// content column that wraps, and an optional suffix. It replaces the kit's
// MessageContent, which rebuilds its child tree on every Measure and Paint.
// messageRow builds its tree once per width and prefix state, then reuses it,
// so Measure on every frame's trailing rows only returns the cached size.
type messageRow struct {
	// prefix draws before the content: a gutter glyph or the reasoning pad.
	prefix ranch.Element
	// prefixStyle animates the prefix glyph: pulse or shimmer wave.
	prefixStyle components.PrefixStyle
	// content is the row body.
	content ranch.Element
	// suffix draws after the content.
	suffix ranch.Element
	// style is the streaming palette used by the prefix animation.
	style components.TextStyle
	// finished draws the prefix settled instead of animated.
	finished bool

	// tree is the laid-out row for width and the current prefix state.
	tree ranch.Element
	// width and stateKey identify what tree was built for.
	width    int
	stateKey int
	// valid reports whether tree is current.
	valid bool
}

// Measure implements ranch.Element. Constraints is a value type in the ranch
// interface, so it cannot be passed by pointer.
func (m *messageRow) Measure(c ranch.Constraints) ranch.Size { //nolint:gocritic // interface signature
	tree := m.ensure(c.MaxWidth)
	if tree == nil {
		return ranch.Size{}
	}
	return tree.Measure(c)
}

// Paint implements ranch.Element.
func (m *messageRow) Paint(p *ranch.Painter) {
	size := p.Size()
	if size.Width <= 0 || size.Height <= 0 {
		return
	}
	tree := m.ensure(size.Width)
	if tree == nil {
		return
	}
	p.Child(tree, ranch.Rect{Width: size.Width, Height: size.Height})
}

// ensure rebuilds the row tree only when its width or prefix state changed.
func (m *messageRow) ensure(width int) ranch.Element {
	key := m.prefixKey()
	if m.valid && m.width == width && m.stateKey == key {
		return m.tree
	}
	m.width = width
	m.stateKey = key
	m.valid = true
	m.tree = m.build(width)
	return m.tree
}

// prefixKey identifies the prefix animation state. The palette colors are
// mixed into the key so a theme switch rebuilds the row.
func (m *messageRow) prefixKey() int {
	if m.prefix == nil {
		return 0
	}
	key := 1
	if !m.finished {
		key += 2
	}
	key = key*8 + int(m.prefixStyle)
	key = key*257 + int(m.style.Foreground)
	key = key*257 + int(m.style.Background)
	key = key*257 + int(m.style.Bar)
	key = key*257 + int(m.style.GlitchA)
	key = key*257 + int(m.style.GlitchB)
	return key
}

// build lays out prefix, content filling the leftover width, and suffix.
func (m *messageRow) build(width int) ranch.Element {
	const gap = 1
	var prefix ranch.Element
	if m.prefix != nil {
		prefix = m.prefixed()
	}
	present := 0
	fixedWidth := 0
	constraints := ranch.Constraints{MaxWidth: width}
	if prefix != nil {
		present++
		fixedWidth += prefix.Measure(constraints).Width
	}
	if m.suffix != nil {
		present++
		fixedWidth += m.suffix.Measure(constraints).Width
	}
	if m.content != nil {
		present++
	}
	children := make([]ranch.Element, 0, 3)
	if prefix != nil {
		children = append(children, prefix)
	}
	if m.content != nil {
		contentStyle := ranch.BoxStyle{Flex: ranch.StyleFlexCol}
		if width > 0 {
			available := width - fixedWidth - gap*(present-1)
			contentStyle.Width = max(available, 1)
		}
		children = append(children, ranch.Box{
			Style:    contentStyle,
			Children: []ranch.Element{m.content},
		})
	}
	if m.suffix != nil {
		children = append(children, m.suffix)
	}
	return ranch.Box{
		Style: ranch.BoxStyle{
			Flex:  ranch.StyleFlexRow,
			Gap:   gap,
			Align: ranch.AlignStart,
		},
		Children: children,
	}
}

// prefixed returns the prefix as an animated or settled element. The animated
// form cycles prefixFrames frames through ranch.Animate; the settled form
// draws the prefix with the plain foreground.
func (m *messageRow) prefixed() ranch.Element {
	if m.finished {
		return m.prefix
	}
	children := make([]ranch.Element, 0, prefixFrames)
	width := m.prefix.Measure(ranch.Constraints{}).Width
	for i := 0; i < prefixFrames; i++ {
		children = append(children, prefixFrame{
			glyph: m.prefix,
			style: m.style,
			kind:  m.prefixStyle,
			phase: float64(i) / prefixFrames,
			width: width,
		})
	}
	return ranch.Animate{
		Children:   children,
		DurationMs: prefixDurationMs,
		Transition: ranch.TransitionTween,
		Ease:       ranch.EaseLinear,
	}
}

// prefixFrame paints a prefix glyph with the pulse or shimmer effect at
// phase. The pulse fades the glyph toward the background; the shimmer waves a
// bright highlight across it.
type prefixFrame struct {
	glyph ranch.Element
	style components.TextStyle
	kind  components.PrefixStyle
	phase float64
	// width is the glyph's measured width, used by the shimmer sweep.
	width int
}

// Measure implements ranch.Element.
func (f prefixFrame) Measure(c ranch.Constraints) ranch.Size { return f.glyph.Measure(c) } //nolint:gocritic // interface signature

// Paint implements ranch.Element.
func (f prefixFrame) Paint(p *ranch.Painter) {
	size := p.Size()
	if size.Width <= 0 || size.Height <= 0 {
		return
	}
	capture := &prefixCapture{width: size.Width, height: size.Height}
	capture.cells = make([]prefixCell, size.Width*size.Height)
	offscreen := element.NewPainterIn(capture, ranch.Rect{Width: size.Width, Height: size.Height}, p.Env())
	offscreen.Child(f.glyph, ranch.Rect{Width: size.Width, Height: size.Height})
	for y := 0; y < size.Height; y++ {
		for x := 0; x < size.Width; x++ {
			c := capture.cells[y*size.Width+x]
			if c.r == 0 {
				continue
			}
			st := c.st
			st.Fg = f.color(c.st.Fg, x)
			p.Set(x, y, c.r, st)
		}
	}
}

// color returns the painted foreground for the glyph's base color at column x.
func (f prefixFrame) color(base ranch.Color, x int) ranch.Color {
	if base == ranch.ColorDefault {
		base = f.style.Foreground
	}
	switch f.kind {
	case components.PrefixShimmerWave:
		return f.shimmer(base, x)
	default:
		return f.pulse(base)
	}
}

// pulse blends the base glyph color toward the background by the pulse phase.
func (f prefixFrame) pulse(base ranch.Color) ranch.Color {
	pulse := 0.5 - 0.5*math.Cos(2*math.Pi*f.phase)
	alpha := 0.25 + 0.75*pulse
	return mixColor(f.style.Background, base, alpha)
}

// shimmer blends the base glyph color toward white by a gaussian around the
// wave position as the highlight sweeps across the glyph width.
func (f prefixFrame) shimmer(base ranch.Color, x int) ranch.Color {
	waveWidth := math.Max(float64(f.width)/3, 1.5)
	pos := f.phase*(float64(f.width)+2*waveWidth) - waveWidth
	denom := 2 * waveWidth * waveWidth
	d := float64(x) - pos
	glow := math.Exp(-(d * d) / denom)
	return mixColor(base, prefixWhite, 0.75*glow)
}

// prefixCapture is an offscreen frame recording the cells the prefix painted.
type prefixCapture struct {
	width, height int
	cells         []prefixCell
}

type prefixCell struct {
	r  rune
	st ranch.Style
}

// Set implements ranch.Frame.
func (c *prefixCapture) Set(x, y int, r rune, st ranch.Style) {
	if x < 0 || y < 0 || x >= c.width || y >= c.height {
		return
	}
	c.cells[y*c.width+x] = prefixCell{r: r, st: st}
}

// Size implements ranch.Frame.
func (c *prefixCapture) Size() ranch.Size {
	return ranch.Size{Width: c.width, Height: c.height}
}

// mixColor blends base toward fg by alpha.
func mixColor(base, fg ranch.Color, alpha float64) ranch.Color {
	br, bg, bb, ok := base.RGB()
	if !ok {
		return fg
	}
	fr, fgg, fb, ok := fg.RGB()
	if !ok {
		return fg
	}
	alpha = math.Max(0, math.Min(alpha, 1))
	mix := func(b, f uint8) uint8 {
		return uint8(math.Round(float64(b) + (float64(f)-float64(b))*alpha))
	}
	return ranch.RGB(mix(br, fr), mix(bg, fgg), mix(bb, fb))
}
