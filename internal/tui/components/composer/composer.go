// Package composer renders the prompt input and owns its local draft state.
package composer

import (
	"errors"
	"strings"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

const maxLines = 6

var errNotCursorKey = errors.New("composer: not a cursor key")

type state struct {
	Draft  string
	Cursor ranch.InputCursor
}

// Component is the prompt input. Draft and cursor live in its local store;
// OnSubmit receives each trimmed submitted text. cursor is the caret the input
// writes through, owned by the component so the pointer stays valid across
// frames the way ranch's nvim-keybind example keeps it.
type Component struct {
	store       *ranch.Store[state]
	cursor      ranch.InputCursor
	Placeholder string
	OnSubmit    func(string)
}

// New returns an empty composer.
func New() *Component {
	return &Component{
		store:       ranch.NewStore(state{}),
		Placeholder: "Message ox",
	}
}

// Render implements ranch.Component.
func (c *Component) Render() ranch.Element {
	draft := ranch.Use(c.store, func(s *state) string { return s.Draft })
	c.cursor = ranch.Use(c.store, func(s *state) ranch.InputCursor { return s.Cursor })
	colors := uikit.UseColors()
	return ranch.Input{
		Style: ranch.InputStyle{
			Color:         colors.Foreground,
			Placeholder:   colors.Muted,
			Cursor:        colors.Accent,
			CursorNative:  true,
			InputType:     ranch.InputTypeMultiLine,
			MaxLine:       maxLines,
			CurPosHandler: c.cursorHandler(),
		},
		Placeholder: c.Placeholder,
		Value:       draft,
		Cursor:      &c.cursor,
		Focused:     true,
		OnChange: func(value string) {
			c.store.Update(func(s *state) { s.Draft = value })
		},
		OnCursorChange: func(next ranch.InputCursor) {
			c.store.Update(func(s *state) { s.Cursor = next })
		},
	}
}

func (c *Component) cursorHandler() ranch.InputCursorHandler {
	return func(key ranch.Key, x, y int) (int, int, error) {
		if key.Kind == ranch.KeyRelease {
			return 0, 0, errNotCursorKey
		}
		if key.Mods == 0 && key.Code == ranch.KeyEnter {
			c.submit()
			return x, y, nil
		}
		return 0, 0, errNotCursorKey
	}
}

func (c *Component) submit() {
	text := strings.TrimSpace(c.store.Get().Draft)
	if text == "" {
		return
	}
	c.cursor = ranch.InputCursor{}
	c.store.Update(func(s *state) {
		s.Draft = ""
		s.Cursor = ranch.InputCursor{}
	})
	if c.OnSubmit != nil {
		c.OnSubmit(text)
	}
}
