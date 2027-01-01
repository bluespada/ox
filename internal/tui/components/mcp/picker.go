// Package mcp renders the /mcp picker: server list, server actions,
// deferred level, and per-tool toggles as single rows, styled after the
// sessions picker. No title, no border.
package mcp

import (
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	tuistate "github.com/bluespada/ox/internal/tui/state"
)

// maxRows bounds the visible rows; the rest scroll. Header rows take one
// extra row each and are not selectable.
const maxRows = 8

const (
	// markerWidth leaves room for the selection marker and its gap.
	markerWidth = 2
	// gapWidth is the space between the label and the detail cluster.
	gapWidth = 1
	// minLabel is the narrowest label column worth showing. Below it the
	// detail cluster drops columns instead.
	minLabel = 16
	// sep joins the detail facts of one row.
	sep = " · "
)

// Picker renders the MCP manager from the shared state store. The cursor
// and scroll offset live here; the app owns navigation and RPC.
type Picker struct {
	cursor *ranch.Store[int]
	offset *ranch.Store[int]
}

// New returns a picker over the shared MCP store.
func New() *Picker {
	return &Picker{cursor: ranch.NewStore(0), offset: ranch.NewStore(0)}
}

// Select moves the list cursor to row.
func (p *Picker) Select(row int) { p.cursor.Set(row) }

// Selected returns the current cursor row.
func (p *Picker) Selected() int { return p.cursor.Get() }

// Move shifts the cursor by delta and clamps it to [0, count-1].
func (p *Picker) Move(delta, count int) {
	if count == 0 {
		p.cursor.Set(0)
		return
	}
	p.cursor.Set(min(max(p.cursor.Get()+delta, 0), count-1))
}

// sameMCP compares states so a fetch that replaces the rows redraws the
// picker while an unrelated write does not.
func sameMCP(a, b tuistate.MCPState) bool {
	if a.Open != b.Open || a.Page != b.Page || a.Server != b.Server || a.Loading != b.Loading || a.Error != b.Error || a.Confirm != b.Confirm || a.ConfirmLabel != b.ConfirmLabel || a.TokenFor != b.TokenFor {
		return false
	}
	if len(a.Header) != len(b.Header) || len(a.Rows) != len(b.Rows) {
		return false
	}
	for i := range a.Header {
		if a.Header[i] != b.Header[i] {
			return false
		}
	}
	for i := range a.Rows {
		if a.Rows[i] != b.Rows[i] {
			return false
		}
	}
	return true
}

// Render implements ranch.Component. The picker is inset one column from
// each edge, like the sessions picker.
func (p *Picker) Render() ranch.Element {
	state := ranch.UseEqual(tuistate.MCP, func(s *tuistate.MCPState) tuistate.MCPState { return *s }, sameMCP)
	if !state.Open {
		return nil
	}
	colors := uikit.UseColors()
	width := max(ranch.TerminalSize().Width, 20)
	inset := max(width-2, 16)
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Width: width, Align: ranch.AlignCenter, Gap: 1},
		Children: []ranch.Element{
			ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Width: inset, Gap: 1},
				Children: []ranch.Element{p.body(state, &colors, inset)},
			},
		},
	}
}

func (p *Picker) body(state tuistate.MCPState, colors *uikit.Colors, inner int) ranch.Element {
	if state.Loading && len(state.Rows) == 0 {
		return ranch.Text{Style: ranch.TextStyle{Color: colors.Muted}, Child: "Loading…"}
	}
	if state.Error != "" && len(state.Rows) == 0 {
		return ranch.Text{Style: ranch.TextStyle{Color: colors.Danger}, Child: state.Error}
	}
	if len(state.Rows) == 0 {
		return p.empty(state, colors)
	}
	cursor := ranch.Use(p.cursor, func(v *int) int { return *v })
	return ranch.ListView{
		Style:        ranch.ScrollStyle{Height: min(len(state.Rows)+len(state.Header), maxRows+len(state.Header))},
		RowHeight:    1,
		Count:        len(state.Rows) + len(state.Header),
		Offset:       p.offset,
		Cursor:       p.cursor,
		CenterCursor: true,
		Row: func(i int) ranch.Element {
			if i < 0 || i >= len(state.Header)+len(state.Rows) {
				return nil
			}
			if i < len(state.Header) {
				return headerLine(state.Header[i], colors)
			}
			ri := i - len(state.Header)
			return row(state.Rows[ri], ri == cursor, colors, inner, state.Confirm && ri == cursor, state.ConfirmLabel)
		},
	}
}

func (p *Picker) empty(state tuistate.MCPState, colors *uikit.Colors) ranch.Element {
	children := make([]ranch.Element, 0, len(state.Header)+2)
	for _, line := range state.Header {
		children = append(children, headerLine(line, colors))
	}
	if state.Page == tuistate.MCPPageList {
		children = append(children, ranch.Text{Style: ranch.TextStyle{Color: colors.Muted}, Child: "no MCP servers"})
		children = append(children, ranch.Text{Style: ranch.TextStyle{Color: colors.Muted}, Child: "add one with: ox mcp add NAME -- COMMAND"})
		children = append(children, ranch.Text{Style: ranch.TextStyle{Color: colors.Muted}, Child: "or: ox mcp add NAME --url URL"})
	} else {
		children = append(children, ranch.Text{Style: ranch.TextStyle{Color: colors.Muted}, Child: "its tools show here once connected"})
	}
	return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Gap: 0}, Children: children}
}

// headerLine keeps a header fact on one row: the list has a fixed row height,
// so a long header clips with an ellipsis instead of spilling into the row
// below.
func headerLine(text string, colors *uikit.Colors) ranch.Element {
	style := ranch.TextStyle{
		Color: colors.Muted,
		Wrap:  ranch.WrapStyle{Overflow: ranch.TextOverflowEllipsis, MaxLine: 1},
	}
	if text == "Needs attention" {
		style.Color = colors.Secondary
		style.Bold = true
	}
	return ranch.Text{Style: style, Child: text}
}

// fitDetail keeps the leading detail facts that fit the columns left after
// the marker and a minimum label. Facts are ordered most significant first, so
// a narrow terminal drops the trailing ones (the config path, an override
// count) instead of wrapping the row or cutting a fact in half.
func fitDetail(detail string, budget int) string {
	if detail == "" || budget <= 0 {
		return ""
	}
	if ranch.StringWidth(detail) <= budget {
		return detail
	}
	parts := strings.Split(detail, sep)
	for n := len(parts) - 1; n > 0; n-- {
		if candidate := strings.Join(parts[:n], sep); ranch.StringWidth(candidate) <= budget {
			return candidate
		}
	}
	// Even the leading fact is too wide: clip it rather than leave the row
	// blank, so the reader still sees which fact was there.
	return clip(parts[0], budget)
}

// clip cuts value to width columns, ending with an ellipsis when it had to.
func clip(value string, width int) string {
	if ranch.StringWidth(value) <= width {
		return value
	}
	if width <= 1 {
		return "…"
	}
	var out strings.Builder
	used := 0
	for _, r := range value {
		w := ranch.StringWidth(string(r))
		if used+w > width-1 {
			break
		}
		out.WriteRune(r)
		used += w
	}
	return out.String() + "…"
}

// row lays one action out as a flexible row: marker and label on the left,
// the detail facts on the right. The label shrinks with an ellipsis, and the
// detail drops trailing facts to stay inside the remaining columns, so a row
// never wraps past its fixed height.
func row(item tuistate.MCPRow, selected bool, colors *uikit.Colors, inner int, confirming bool, confirmLabel string) ranch.Element {
	marker := ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Width: 1}}
	labelStyle := ranch.TextStyle{
		Color: colors.Foreground,
		Wrap:  ranch.WrapStyle{Overflow: ranch.TextOverflowEllipsis, MaxLine: 1},
	}
	if selected {
		marker.Children = []ranch.Element{ranch.Text{Style: ranch.TextStyle{Color: colors.Accent, Bold: true}, Child: "›"}}
		labelStyle.Bold = true
	}
	label := item.Label
	detail := item.Detail
	if confirming {
		label = confirmLabel
		detail = ""
	}
	children := []ranch.Element{
		marker,
		ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Grow: 1, Shrink: 1, MinWidth: minLabel},
			Children: []ranch.Element{ranch.Text{Style: labelStyle, Child: label}},
		},
	}
	budget := max(inner-markerWidth-gapWidth-minLabel, 0)
	if detail := fitDetail(detail, budget); detail != "" {
		style := ranch.TextStyle{
			Color: colors.Muted,
			Wrap:  ranch.WrapStyle{Overflow: ranch.TextOverflowEllipsis, MaxLine: 1},
		}
		if selected {
			style.Color = colors.Secondary
		}
		children = append(children, ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Shrink: 0},
			Children: []ranch.Element{ranch.Text{Style: style, Child: detail}},
		})
	}
	return ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1}, Children: children}
}
