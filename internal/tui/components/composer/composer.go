// Package composer renders the prompt input and owns its local draft state.
package composer

import (
	"errors"
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/components/sigils"
)

var errNotCursorKey = errors.New("composer: not a cursor key")

// maxLines bounds the composer rows from the terminal height the way pi's
// editor does: at least 5 rows, otherwise 30% of the screen.
func maxLines(rows int) int {
	if rows <= 0 {
		return 6
	}
	return max(5, rows*3/10)
}

type state struct {
	Draft  string
	Cursor ranch.InputCursor
}

// Component is the prompt input. Draft and cursor live in its local store;
// OnSubmit receives each trimmed submitted text. cursor is the caret the input
// writes through, owned by the component so the pointer stays valid across
// frames the way ranch's nvim-keybind example keeps it. OnKey asks the app
// before built-in editing, so an open menu can take navigation and accept
// keys. OnQuery reports every draft or caret change so completions update.
type Component struct {
	store       *ranch.Store[state]
	cursor      ranch.InputCursor
	Placeholder string
	OnSubmit    func(string)
	OnKey       func(ranch.Key) bool
	OnQuery     func(draft string, cursor ranch.InputCursor)
}

// New returns an empty composer.
func New() *Component {
	return &Component{
		store:       ranch.NewStore(state{}),
		Placeholder: "Message ox",
	}
}

// highlightSigils splits one draft line into base runs and bold accent $skill
// and @mention tokens so the composer paints the references in the primary
// color while they are typed.
func highlightSigils(line string, color ranch.Color) []ranch.Span {
	var spans []ranch.Span
	start := 0
	for _, token := range sigils.Tokens(line) {
		if start < token.Start {
			spans = append(spans, ranch.Span{Text: line[start:token.Start]})
		}
		spans = append(spans, ranch.Span{
			Text:  line[token.Start:token.End],
			Style: ranch.TextStyle{Color: color, Bold: true},
		})
		start = token.End
	}
	if start < len(line) {
		spans = append(spans, ranch.Span{Text: line[start:]})
	}
	return spans
}

// Render implements ranch.Component. The accent bar on the left is a box
// border, so it spans every row the input grows to and shrinks with it.
func (c *Component) Render() ranch.Element {
	draft := ranch.Use(c.store, func(s *state) string { return s.Draft })
	c.cursor = ranch.Use(c.store, func(s *state) ranch.InputCursor { return s.Cursor })
	colors := uikit.UseColors()
	lines := maxLines(ranch.TerminalSize().Height)
	input := ranch.Input{
		Style: ranch.InputStyle{
			Color:         colors.Foreground,
			Placeholder:   colors.Muted,
			Cursor:        colors.Accent,
			CursorNative:  true,
			InputType:     ranch.InputTypeMultiLine,
			MaxLine:       lines,
			CurPosHandler: c.cursorHandler(),
			Highlight: func(line string) []ranch.Span {
				return highlightSigils(line, colors.Accent)
			},
		},
		Placeholder: c.Placeholder,
		Value:       draft,
		Cursor:      &c.cursor,
		Focused:     true,
		OnChange: func(value string) {
			c.store.Update(func(s *state) { s.Draft = value })
			c.notifyQuery()
		},
		OnCursorChange: func(next ranch.InputCursor) {
			c.store.Update(func(s *state) { s.Cursor = next })
			c.notifyQuery()
		},
	}
	return ranch.Box{
		Style: ranch.BoxStyle{
			Flex:    ranch.StyleFlexCol,
			Border:  ranch.BorderStyleCustom{Left: true, Vertical: '┃'},
			Color:   colors.Accent,
			Padding: ranch.Padding{Left: 1},
		},
		Children: []ranch.Element{input},
	}
}

func (c *Component) cursorHandler() ranch.InputCursorHandler {
	return func(key ranch.Key, x, y int) (int, int, error) {
		if key.Kind == ranch.KeyRelease {
			return 0, 0, errNotCursorKey
		}
		if c.OnKey != nil && c.OnKey(key) {
			return x, y, nil
		}
		if key.Mods == 0 && key.Code == ranch.KeyEnter {
			c.submit()
			return x, y, nil
		}
		return 0, 0, errNotCursorKey
	}
}

// Draft returns the current prompt text.
func (c *Component) Draft() string {
	return c.store.Get().Draft
}

// Cursor returns the caret position in the current draft.
func (c *Component) Cursor() ranch.InputCursor {
	return c.store.Get().Cursor
}

// Replace replaces draft bytes [start, end) with text and moves the caret to
// the end of text.
func (c *Component) Replace(start, end int, text string) {
	current := c.store.Get()
	start = min(max(start, 0), len(current.Draft))
	end = min(max(end, start), len(current.Draft))
	next := current.Draft[:start] + text + current.Draft[end:]
	cursor := cursorAtOffset(next, start+len(text))
	c.store.Set(state{Draft: next, Cursor: cursor})
	c.notifyQuery()
}

func (c *Component) notifyQuery() {
	if c.OnQuery == nil {
		return
	}
	current := c.store.Get()
	c.OnQuery(current.Draft, current.Cursor)
}

func cursorAtOffset(draft string, offset int) ranch.InputCursor {
	offset = min(max(offset, 0), len(draft))
	lineStart := strings.LastIndexByte(draft[:offset], '\n') + 1
	return ranch.InputCursor{
		X: max(ranch.StringWidth(draft[lineStart:offset]), 0),
		Y: strings.Count(draft[:offset], "\n"),
	}
}

func (c *Component) submit() {
	text := strings.TrimSpace(c.store.Get().Draft)
	if text == "" {
		return
	}
	c.store.Update(func(s *state) {
		s.Draft = ""
		s.Cursor = ranch.InputCursor{}
	})
	c.notifyQuery()
	if c.OnSubmit != nil {
		c.OnSubmit(text)
	}
}
