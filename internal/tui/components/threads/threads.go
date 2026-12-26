// Package threads renders the conversation transcript.
package threads

import (
	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
)

// Kind selects how one transcript row renders.
type Kind uint8

const (
	// KindUser is a user message.
	KindUser Kind = iota
	// KindAssistant is an assistant message rendered as markdown.
	KindAssistant
	// KindTool is one tool call row.
	KindTool
	// KindReasoning is assistant reasoning rendered as muted markdown.
	KindReasoning
)

// Item is one transcript row.
type Item struct {
	Kind Kind
	Name string
	Text string
}

type state struct {
	Items []Item
}

// Threads is the transcript pane. Its item list is local state; each row keeps
// its own local component state, such as the markdown renderer.
type Threads struct {
	store *ranch.Store[state]
	rows  []row
}

// New returns a transcript pane with the given initial rows.
func New(items ...Item) *Threads {
	return &Threads{store: ranch.NewStore(state{Items: append([]Item(nil), items...)})}
}

// SetItems replaces the transcript rows.
func (t *Threads) SetItems(items []Item) {
	t.store.Update(func(s *state) { s.Items = append([]Item(nil), items...) })
}

// Append adds one row to the transcript.
func (t *Threads) Append(item Item) {
	t.store.Update(func(s *state) { s.Items = append(s.Items, item) })
}

// AppendText adds streaming assistant text, extending the trailing assistant
// row when one is already last. Rows are copied before they change so a
// Snapshot taken on another goroutine keeps reading the older backing array.
func (t *Threads) AppendText(delta string) {
	if delta == "" {
		return
	}
	t.store.Update(func(s *state) {
		items := cloneItems(s.Items)
		if n := len(items); n > 0 && items[n-1].Kind == KindAssistant {
			items[n-1].Text += delta
			s.Items = items
			return
		}
		s.Items = append(items, Item{Kind: KindAssistant, Text: delta})
	})
}

// AppendReasoning adds streaming reasoning text, extending the trailing
// reasoning row when one is already last.
func (t *Threads) AppendReasoning(delta string) {
	if delta == "" {
		return
	}
	t.store.Update(func(s *state) {
		items := cloneItems(s.Items)
		if n := len(items); n > 0 && items[n-1].Kind == KindReasoning {
			items[n-1].Text += delta
			s.Items = items
			return
		}
		s.Items = append(items, Item{Kind: KindReasoning, Text: delta})
	})
}

// StartTool appends a tool row for a call that just started.
func (t *Threads) StartTool(name, args string) {
	t.store.Update(func(s *state) {
		s.Items = append(s.Items, Item{Kind: KindTool, Name: name, Text: args})
	})
}

// FinishTool updates the latest matching tool row with its result or error.
func (t *Threads) FinishTool(name, result, errText string) {
	t.store.Update(func(s *state) {
		text := result
		if errText != "" {
			text = errText
		}
		items := cloneItems(s.Items)
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].Kind == KindTool && items[i].Name == name {
				items[i].Text = text
				s.Items = items
				return
			}
		}
		s.Items = append(items, Item{Kind: KindTool, Name: name, Text: text})
	})
}

// AppendError appends an assistant error notice.
func (t *Threads) AppendError(text string) {
	if text == "" {
		return
	}
	t.store.Update(func(s *state) {
		s.Items = append(s.Items, Item{Kind: KindAssistant, Text: "error: " + text})
	})
}

// Snapshot returns a copy of the transcript rows.
func (t *Threads) Snapshot() []Item {
	items := t.store.Use().Items
	return cloneItems(items)
}

func cloneItems(items []Item) []Item {
	return append([]Item(nil), items...)
}

// Render implements ranch.Component.
func (t *Threads) Render() ranch.Element {
	items := t.store.Use().Items
	colors := uikit.UseColors()
	width := max(ranch.TerminalSize().Width, 1)
	if len(t.rows) != len(items) {
		t.rows = make([]row, len(items))
	}
	rows := make([]ranch.Element, 0, len(items))
	for i, item := range items {
		if t.rows[i] == nil || t.rows[i].kind() != item.Kind {
			t.rows[i] = newRow(item.Kind)
		}
		if element := t.rows[i].render(item, colors, width); element != nil {
			rows = append(rows, element)
		}
	}
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
		Children: []ranch.Element{
			ranch.ScrollView{Child: ranch.Column(rows...)},
		},
	}
}

type row interface {
	kind() Kind
	render(item Item, colors uikit.Colors, width int) ranch.Element
}

func newRow(kind Kind) row {
	switch kind {
	case KindAssistant:
		return &messageRow{}
	case KindReasoning:
		return &reasoningRow{}
	case KindTool:
		return &toolRow{}
	default:
		return &userRow{}
	}
}
