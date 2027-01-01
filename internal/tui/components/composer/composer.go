// Package composer renders the prompt input and owns its local draft state.
package composer

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/components/sigils"
)

var errNotCursorKey = errors.New("composer: not a cursor key")

// maxLines bounds the composer rows from the terminal height: at least 5 rows,
// otherwise 30% of the screen.
func maxLines(rows int) int {
	if rows <= 0 {
		return 6
	}
	return max(5, rows*3/10)
}

const (
	// largePasteLines and largePasteRunes bound a paste inserted as-is;
	// pastes past either bound collapse to a marker.
	largePasteLines = 10
	largePasteRunes = 1000
)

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
// A paste past the large-paste bounds collapses to a [paste #N ...] marker
// in the draft whose full text lives in pastes and expands on submit.
type Component struct {
	Obscure     bool
	store       *ranch.Store[state]
	cursor      ranch.InputCursor
	pastes      map[string]string
	pasteSeq    int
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
		Placeholder:  c.Placeholder,
		ObscureText:  c.Obscure,
		ObscureLabel: "*",
		Value:        draft,
		Cursor:       &c.cursor,
		Focused:      true,
		PasteHandler: func(paste ranch.PasteContext) (string, error) { return c.pasteText(paste), nil },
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

// pasteText returns the text one paste inserts. A pasted or dropped file list
// inserts its paths, one per line, and never collapses to a marker: the paths
// are the payload the agent reads, however many files the drop carried.
func (c *Component) pasteText(paste ranch.PasteContext) string {
	if len(paste.Files) > 0 {
		paths := make([]string, 0, len(paste.Files))
		for _, file := range paste.Files {
			paths = append(paths, file.Path)
		}
		return strings.Join(paths, "\n")
	}
	if c.Obscure {
		return strings.TrimSpace(paste.Text)
	}
	return c.collapsePaste(paste.Text)
}

// Insert inserts text at the caret. Used by pastes that arrive outside the
// input, such as a clipboard image written to a temporary file.
func (c *Component) Insert(text string) {
	if text == "" {
		return
	}
	current := c.store.Get()
	at := offsetAtCursor(current.Draft, current.Cursor)
	c.Replace(at, at, text)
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

// offsetAtCursor is the inverse of cursorAtOffset: the byte offset in draft
// where cursor sits.
func offsetAtCursor(draft string, cursor ranch.InputCursor) int {
	line, offset := 0, 0
	for offset < len(draft) && line < cursor.Y {
		if draft[offset] == '\n' {
			line++
		}
		offset++
	}
	for col := 0; col < cursor.X && offset < len(draft) && draft[offset] != '\n'; col++ {
		_, size := utf8.DecodeRuneInString(draft[offset:])
		offset += size
	}
	return offset
}

func cursorAtOffset(draft string, offset int) ranch.InputCursor {
	offset = min(max(offset, 0), len(draft))
	lineStart := strings.LastIndexByte(draft[:offset], '\n') + 1
	return ranch.InputCursor{
		X: max(ranch.StringWidth(draft[lineStart:offset]), 0),
		Y: strings.Count(draft[:offset], "\n"),
	}
}

// collapsePaste returns the text a paste inserts: the paste as-is within
// the bounds, otherwise a marker standing in for it in the draft.
func (c *Component) collapsePaste(text string) string {
	lines := strings.Count(text, "\n") + 1
	runes := utf8.RuneCountInString(text)
	if lines <= largePasteLines && runes <= largePasteRunes {
		return text
	}
	c.pasteSeq++
	var marker string
	if lines > largePasteLines {
		marker = fmt.Sprintf("[paste #%d +%d lines]", c.pasteSeq, lines)
	} else {
		marker = fmt.Sprintf("[paste #%d %d chars]", c.pasteSeq, runes)
	}
	if c.pastes == nil {
		c.pastes = map[string]string{}
	}
	c.pastes[marker] = text
	return marker
}

// expandPastes swaps each marker still in draft for its pasted text and
// drops the registry, so a marker the user deleted submits literally.
func (c *Component) expandPastes(draft string) string {
	for marker, text := range c.pastes {
		draft = strings.ReplaceAll(draft, marker, text)
	}
	clear(c.pastes)
	return draft
}

func (c *Component) submit() {
	text := strings.TrimSpace(c.expandPastes(c.store.Get().Draft))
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
