// Package registry maps slots on the TUI shell to native components. The shell
// renders whatever is registered; the built-in features register through
// native.Register, and any other native component registers the same way.
package registry

import (
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/complete"
	"github.com/bluespada/ox/internal/tui/state"
)

var (
	// ErrInvalidEntry reports a missing name, build function, or unknown slot.
	ErrInvalidEntry = errors.New("registry: invalid entry")
	// ErrDuplicateName reports a second registration with the same name.
	ErrDuplicateName = errors.New("registry: duplicate name")
)

// Slot names a fixed region of the shell layout. Slots render top to bottom
// in the order of Slots: transcript, widget, loading indicator, composer,
// completion menu, footer.
type Slot string

const (
	SlotTranscript Slot = "transcript"
	SlotWidget     Slot = "widget"
	SlotLoading    Slot = "loading"
	SlotComposer   Slot = "composer"
	SlotCompletion Slot = "completion"
	SlotFooter     Slot = "footer"
)

// slots lists every slot in layout order. It is private so no caller can
// reorder or truncate the layout; Slots returns a copy.
var slots = [...]Slot{SlotTranscript, SlotWidget, SlotLoading, SlotComposer, SlotCompletion, SlotFooter}

// Slots returns a copy of every slot in layout order, so a caller cannot
// reorder or truncate the layout.
func Slots() []Slot { return slices.Clone(slots[:]) }

func (s Slot) valid() bool {
	for _, slot := range slots {
		if slot == s {
			return true
		}
	}
	return false
}

// Deps is what the shell hands a component when it builds it. Submit receives
// a prompt; Flush returns every queued message to restore to the draft;
// Cancel stops the running turn.
type Deps struct {
	Store  *state.Store
	Submit func(prompt string)
	Flush  func() (string, bool)
	Cancel func()
	Quit   func()
	// Complete supplies the /command, @file, and $skill sources the composer
	// completes from. A zero value disables the menu.
	Complete complete.Sources
	// Chrome reports the rows the shell draws outside the transcript on the
	// current frame, so the transcript bounds its viewport to the space left.
	Chrome func() int
	// Sessions lists the resumable sessions for the picker's tab and query.
	Sessions func(tab int, query string) []state.SessionItem
	// OnResume receives the session ID chosen in the picker.
	OnResume func(id string)
	// CWD is the workspace path the status line shows, abbreviated under
	// Home to ~.
	CWD string
	// Home is the home directory CWD is abbreviated against.
	Home string
}

// Entry is one registered native component. Build runs once, before the first
// frame, and returns the component the shell renders for the entry's slot.
type Entry struct {
	Name  string
	Slot  Slot
	Order int
	Build func(Deps) ranch.Component
}

// Registry holds the native components by name.
type Registry struct {
	entries map[string]Entry
}

// New returns an empty registry.
func New() *Registry {
	return &Registry{entries: map[string]Entry{}}
}

// Register adds entry. A missing name, unknown slot, nil Build, or duplicate
// name is an error. Register before the shell's first frame.
func (r *Registry) Register(entry Entry) error {
	switch {
	case entry.Name == "":
		return fmt.Errorf("%w: empty name", ErrInvalidEntry)
	case !entry.Slot.valid():
		return fmt.Errorf("%w: unknown slot %q", ErrInvalidEntry, entry.Slot)
	case entry.Build == nil:
		return fmt.Errorf("%w: %q has no Build", ErrInvalidEntry, entry.Name)
	}
	if _, exists := r.entries[entry.Name]; exists {
		return fmt.Errorf("%w: %q already registered", ErrDuplicateName, entry.Name)
	}
	r.entries[entry.Name] = entry
	return nil
}

// Entries returns the entries registered in slot sorted by Order, then Name.
func (r *Registry) Entries(slot Slot) []Entry {
	entries := make([]Entry, 0, len(r.entries))
	for _, entry := range r.entries {
		if entry.Slot == slot {
			entries = append(entries, entry)
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Order != entries[j].Order {
			return entries[i].Order < entries[j].Order
		}
		return entries[i].Name < entries[j].Name
	})
	return entries
}

// Built is one component built for a slot, held with its registration name so
// a retained list scope can key it stably.
type Built struct {
	Name      string
	Component ranch.Component
}

// Build constructs every registered component grouped by slot, in Entries
// order within each slot.
func (r *Registry) Build(deps Deps) map[Slot][]Built {
	built := make(map[Slot][]Built, len(slots))
	for _, slot := range slots {
		for _, entry := range r.Entries(slot) {
			built[slot] = append(built[slot], Built{Name: entry.Name, Component: entry.Build(deps)})
		}
	}
	return built
}
