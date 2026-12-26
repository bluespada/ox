// Package transcript renders the conversation transcript in the Claude Code
// shell style: one element per user prompt, a bullet and streamed markdown for
// each assistant answer, and tool rows with their result under a status glyph.
package transcript

import (
	"slices"
	"strconv"
	"time"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"

	"github.com/bluespada/ox/internal/tui/features/markdown"
	"github.com/bluespada/ox/internal/tui/state"
)

const (
	// pulsePeriodMs is one full pulse of a pending tool row's dot.
	pulsePeriodMs = 1200

	// Tool rows keep their arguments on one short line and show at most a few
	// result lines, so a large code call or listing does not bury the reply.
	maxArgRunes    = 64
	maxResultLines = 4
	maxResultRunes = 160

	promptGlyph = "❯"
	replyGlyph  = "●"
	emptyText   = "Type a prompt and press Enter."
)

// TranscriptState is the transcript's own state: the scroll position, the
// chrome rows the shell draws around it, and one Row per entry identity so a
// row's markdown and pulse clock survive entry revisions.
type TranscriptState struct {
	Store  *state.Store
	offset *ranch.Store[int]
	scroll scroller
	chrome func() int

	rows map[uint64]*Row
}

// NewTranscriptState returns the transcript state for store. chrome reports the
// rows the shell draws outside the transcript, so the scroll view follows the
// real viewport.
func NewTranscriptState(store *state.Store, chrome func() int) *TranscriptState {
	offset := ranch.NewStore(0)
	return &TranscriptState{
		Store:  store,
		offset: offset,
		scroll: scroller{offset: offset, pinned: true},
		chrome: chrome,
		rows:   map[uint64]*Row{},
	}
}

// scroller keeps the scroll offset pinned to the end while the user has not
// scrolled away from it. The end offset is not known when Render runs: the row
// scopes are unbuilt then, so the content measures as empty. Instead the
// scroller asks for an offset past the end; the ScrollView clamps it to the
// real end on paint and writes the clamped value back, which the next frame
// reads as the end.
type scroller struct {
	offset *ranch.Store[int]
	pinned bool
	asked  bool
	wrote  int
	end    int
}

// pastEnd is an offset past any content, asking the ScrollView to clamp to the
// real end. A value large enough that no transcript reaches it.
const pastEnd = 1 << 30

// follow re-pins the view on the next paint when pinned, and releases the pin
// when something other than this scroller moved the offset away from the end.
func (s *scroller) follow() {
	observed := s.offset.Get()
	if s.asked {
		// The ScrollView clamped our request: record the real end.
		s.asked = false
		s.end = observed
		return
	}
	if observed != s.wrote {
		s.pinned = observed >= s.end
		s.wrote = observed
	}
	if s.pinned {
		s.offset.Set(pastEnd)
		s.asked = true
		s.wrote = pastEnd
	}
}

// Transcript draws the transcript through its state.
type Transcript struct {
	State *TranscriptState
}

// New returns a transcript for store. chrome reports the rows the shell draws
// outside it.
func New(store *state.Store, chrome func() int) *Transcript {
	return &Transcript{State: NewTranscriptState(store, chrome)}
}

// Render implements ranch.Component. Each row is its own retained scope keyed
// by entry identity, so a settled row is never rebuilt and a streaming row
// rebuilds alone.
func (t *Transcript) Render() ranch.Element {
	st := t.State
	entries := ranch.UseEqual(st.Store, func(s *state.State) []state.Entry {
		return slices.Clone(s.Entries)
	}, entriesEqual)
	inline := ranch.Use(st.Store, func(s *state.State) bool { return s.Inline })
	busy := ranch.Use(st.Store, func(s *state.State) bool { return s.Status.Busy })
	colors := uikit.UseColors()
	size := ranch.TerminalSize()
	width := max(size.Width-2, 1)

	visible := make([]state.Entry, 0, len(entries))
	for _, entry := range entries {
		if !pendingPlaceholder(entry) {
			visible = append(visible, entry)
		}
	}
	if len(visible) == 0 {
		st.prune(nil)
		return st.welcome(colors, inline)
	}
	st.prune(visible)

	rows := ranch.For(visible, entryKey, func(entry state.Entry) ranch.Element {
		return st.row(entry, colors, width, busy)
	})
	// ranch.For returns a plain box: take its children so the gap lives on the
	// box that holds the rows, keeping one blank line between them.
	content := ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Gap: 1}}
	if box, ok := rows.(ranch.Box); ok {
		content.Children = box.Children
	} else {
		content.Children = []ranch.Element{rows}
	}
	if inline {
		return content
	}
	st.scroll.follow()
	return ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexCol, Grow: 1, Shrink: 1},
		Children: []ranch.Element{
			ranch.ScrollView{Offset: st.offset, Child: content},
		},
	}
}

// prune drops the rows of entries that left the transcript, so a long session
// does not keep one Row per entry it ever showed.
func (s *TranscriptState) prune(visible []state.Entry) {
	if len(s.rows) <= len(visible) {
		return
	}
	live := make(map[uint64]bool, len(visible))
	for _, entry := range visible {
		live[entry.ID] = true
	}
	for id := range s.rows {
		if !live[id] {
			delete(s.rows, id)
		}
	}
}

// row returns the retained row for entry, reusing it across revision changes
// so its markdown and pulse clock survive.
func (s *TranscriptState) row(entry state.Entry, colors uikit.Colors, width int, busy bool) ranch.Element {
	r, ok := s.rows[entry.ID]
	if !ok {
		r = &Row{}
		s.rows[entry.ID] = r
	}
	r.entry, r.colors, r.width, r.animate = entry, colors, width, busy
	return r.element()
}

// entryKey keys one row by its entry identity and revision, so a row keeps
// its scope while the entry holds and a changed entry gets a fresh scope; a
// removed entry loses its scope. The Row itself lives in TranscriptState.rows
// keyed by identity alone, so its markdown and pulse clock survive.
func entryKey(entry state.Entry) string {
	return strconv.FormatUint(entry.ID, 10) + ":" + strconv.FormatUint(entry.Rev, 10)
}

// welcome draws the startup block on an empty transcript.
func (s *TranscriptState) welcome(colors uikit.Colors, inline bool) ranch.Element {
	block := Welcome{Colors: colors}.Render()
	if inline {
		return block
	}
	return ranch.ScrollView{Offset: s.offset, Child: ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol},
		Children: []ranch.Element{block},
	}}
}

// entriesEqual compares entry slices by revision; the selector returns a clone
// because entries change in place and a shared backing array would compare
// equal to itself.
func entriesEqual(a, b []state.Entry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Rev != b[i].Rev {
			return false
		}
	}
	return true
}

// pendingPlaceholder reports an assistant entry that has no content yet; the
// loading indicator shows its state instead.
func pendingPlaceholder(entry state.Entry) bool {
	return entry.Role == state.RoleAssistant && entry.Pending && entry.Text == "" && entry.Error == ""
}



// Row is one entry's retained row: its entry as of the last draw, the width
// and animate flag it was drawn at, and the component state that must survive
// across frames.
type Row struct {
	entry   state.Entry
	colors  uikit.Colors
	width   int
	animate bool

	md *markdown.Markdown
	at time.Time
}

// element draws the row for its entry.
func (r *Row) element() ranch.Element {
	entry := r.entry
	if entryHasMarkdown(entry) && entry.Text != "" {
		if r.md == nil {
			r.md = &markdown.Markdown{State: markdown.NewState()}
		}
		r.md.State.Set(entry.Text)
		if !entry.Pending {
			r.md.State.All()
		}
	}
	switch entry.Role {
	case state.RoleUser:
		return User{Colors: r.colors, Prompt: entry.Text}.Render()
	case state.RoleAssistant:
		return r.assistant(entry)
	case state.RoleTool:
		return r.tool(entry)
	case state.RoleCompact:
		return r.compact(entry)
	case state.RoleCompactNotice:
		return Notice{Colors: r.colors, Tokens: entry.TokensBefore}.Render()
	default:
		return Info{Colors: r.colors, Note: entry.Text}.Render()
	}
}

func (r *Row) assistant(entry state.Entry) ranch.Element {
	if entry.Error != "" {
		return Assistant{
			Entry:  entry,
			Body:   ranch.Text{Style: ranch.TextStyle{Color: r.colors.Danger}, Child: entry.Error},
			Colors: r.colors,
		}.Render()
	}
	if r.md == nil || entry.Text == "" {
		return Assistant{Entry: entry, Colors: r.colors}.Render()
	}
	r.md.Colors, r.md.Width, r.md.Animate = r.colors, max(r.width-2, 1), entry.Pending && r.animate
	return Assistant{Entry: entry, Body: r.md.Render(), Colors: r.colors}.Render()
}

func (r *Row) compact(entry state.Entry) ranch.Element {
	if r.md == nil || entry.Text == "" {
		return Compact{Entry: entry, Colors: r.colors}.Render()
	}
	r.md.Colors, r.md.Width, r.md.Animate = r.colors, max(r.width-2, 1), false
	return Compact{Entry: entry, Body: r.md.Render(), Colors: r.colors}.Render()
}

// tool draws a pending tool row on the frame clock with a measured pulse that
// advances from the tool call's start time. The turn end clears Pending and
// Animate, which drops the pulse and stops the frame clock.
func (r *Row) tool(entry state.Entry) ranch.Element {
	if !entry.Pending || !r.animate {
		return Tool{Entry: entry, Colors: r.colors}.Render()
	}
	started := time.UnixMilli(entry.StartedAtMs)
	if entry.StartedAtMs == 0 {
		started = time.Now()
	}
	return toolPulse{Entry: entry, Colors: r.colors, Started: started}
}

// entryHasMarkdown reports whether a row draws markdown.
func entryHasMarkdown(entry state.Entry) bool {
	switch entry.Role {
	case state.RoleAssistant:
		return entry.Text != "" && entry.Error == ""
	case state.RoleCompact:
		return entry.Text != ""
	}
	return false
}


