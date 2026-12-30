package completion

import "github.com/bluespada/ranch"

// Menu is the completion popup over the shared picker state. It owns the
// picker operations; the rows themselves come from the shared List layout so
// every sigil renders the same way.
type Menu struct {
	store *ranch.Store[State]
	list  *List
}

// NewMenu returns a menu over store, creating one when nil.
func NewMenu(store *ranch.Store[State]) *Menu {
	if store == nil {
		store = ranch.NewStore(State{})
	}
	return &Menu{store: store, list: NewList(store)}
}

// Open shows the candidates for query and selects the first one.
func (m *Menu) Open(query Query, items []Item) {
	m.store.Set(State{Open: true, Query: query, Items: append([]Item(nil), items...)})
	m.list.Select(0)
}

// Set replaces the candidates and selects the first one.
func (m *Menu) Set(items []Item) {
	m.store.Set(State{Open: len(items) > 0, Items: append([]Item(nil), items...)})
	m.list.Select(0)
}

// Close clears the candidates and the active query.
func (m *Menu) Close() {
	m.store.Set(State{})
	m.list.Select(0)
}

// Move shifts the selected row by delta, clamped to the candidates.
func (m *Menu) Move(delta int) {
	next := 0
	m.store.Update(func(s *State) {
		if len(s.Items) == 0 {
			s.Selected = 0
			return
		}
		s.Selected = min(max(s.Selected+delta, 0), len(s.Items)-1)
		next = s.Selected
	})
	m.list.Select(next)
}

// Selected reports the selected candidate.
func (m *Menu) Selected() (Item, bool) {
	state := m.store.Get()
	if len(state.Items) == 0 || state.Selected < 0 || state.Selected >= len(state.Items) {
		return Item{}, false
	}
	return state.Items[state.Selected], true
}

// Query reports the active completion query.
func (m *Menu) Query() Query {
	return m.store.Get().Query
}

// Active reports whether the menu is open.
func (m *Menu) Active() bool {
	return m.store.Get().Open
}

// Render implements ranch.Component.
func (m *Menu) Render() ranch.Element {
	return m.list.Render()
}
