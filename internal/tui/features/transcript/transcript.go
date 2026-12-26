// Package transcript renders the conversation transcript in the Claude Code
// shell style: one element per user prompt, a bullet and streamed markdown for
// each assistant answer, and tool rows with their result under a status glyph.
package transcript

import (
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
// chrome rows the shell draws around it, and the split between the frozen
// transcript and the streaming tail. Frozen entries are settled and rebuilt
// only when they change; the streaming tail holds the pending entries of a
// running turn and merges into the frozen list when Busy turns false.
type TranscriptState struct {
	Store  *state.Store
	offset *ranch.Store[int]
	scroll scroller
	chrome func() int

	rows map[uint64]*Row

	frozenView *FreezedTranscript
	liveView   *StreamingTranscript
}

// NewTranscriptState returns the transcript state for store. chrome reports the
// rows the shell draws outside the transcript, so the scroll view follows the
// real viewport.
func NewTranscriptState(store *state.Store, chrome func() int) *TranscriptState {
	offset := ranch.NewStore(0)
	st := &TranscriptState{
		Store:  store,
		offset: offset,
		scroll: scroller{offset: offset, pinned: true},
		chrome: chrome,
		rows:   map[uint64]*Row{},
	}
	st.frozenView = &FreezedTranscript{State: st}
	st.liveView = &StreamingTranscript{State: st}
	return st
}

// scroller keeps the scroll offset pinned to the end while the user has not
// scrolled away from it. The end offset is not known when Render runs, so the
// scroller asks for an offset past the end; the ScrollView clamps it on paint
// and writes the real end back. The store version tells the clamp write apart
// from a user wheel write: exactly one write follows the request when the
// engine clamps, and any extra write means something else moved the offset.
type scroller struct {
	offset  *ranch.Store[int]
	pinned  bool
	asked   bool
	wrote   int
	end     int
	version uint64
}

// pastEnd is an offset past any content, asking the ScrollView to clamp to the
// real end. A value large enough that no transcript reaches it.
const pastEnd = 1 << 30

// follow re-pins the view on the next paint when pinned, and releases the pin
// when anything above the clamp wrote the offset away from the end.
func (s *scroller) follow() {
	observed := s.offset.Get()
	if s.asked {
		delta := s.offset.Version() - s.version
		switch {
		case delta <= 1:
			// The clamp has not written yet; keep the request pending.
			return
		case delta == 2:
			s.asked = false
			s.end = observed
			s.wrote = observed
		default:
			// Another writer, such as the user's wheel, moved the offset.
			s.asked = false
			s.pinned = false
			s.wrote = observed
		}
	}
	if observed != s.wrote {
		s.pinned = observed >= s.end
		s.wrote = observed
	}
	if s.pinned {
		s.version = s.offset.Version()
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

// Render implements ranch.Component. It mounts the frozen half and the
// streaming half so each reads its own state revision and rebuilds alone. The
// outer scope only watches structural changes: entry count and CommitRev.
func (t *Transcript) Render() ranch.Element {
	st := t.State
	total := ranch.Use(st.Store, func(s *state.State) int { return len(s.Entries) })
	ranch.Use(st.Store, func(s *state.State) uint64 { return s.CommitRev })
	inline := ranch.Use(st.Store, func(s *state.State) bool { return s.Inline })
	colors := uikit.UseColors()
	if total == 0 {
		return st.welcome(colors, inline)
	}
	st.prune(st.Store.Get().Entries)
	children := []ranch.Element{ranch.Mount(st.frozenView)}
	if st.Store.Get().Streaming() {
		children = append(children, ranch.Mount(st.liveView))
	}
	body := ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol, Gap: 1},
		Children: children,
	}
	if inline {
		// Inline drawing has no viewport: the whole transcript is the frame.
		return body
	}
	st.scroll.follow()
	return ranch.Box{
		Style: ranch.BoxStyle{
			Flex:       ranch.StyleFlexCol,
			Grow:       1,
			Shrink:     1,
			Background: colors.Background,
		},
		Children: []ranch.Element{ranch.ScrollView{Offset: st.offset, Child: body}},
	}
}

// frozenView is the committed part of the transcript: the entries before the
// pending tail, valid at CommitRev.
type frozenView struct {
	Rev  uint64
	List []state.Entry
}

// liveView is the pending tail, valid at StreamRev.
type liveView struct {
	Rev  uint64
	List []state.Entry
}

// pendingCut is the index where the trailing pending entries start. Entries
// before it are settled and frozen; the rest are the streaming tail.
func pendingCut(list []state.Entry) int {
	cut := len(list)
	for cut > 0 && list[cut-1].Pending {
		cut--
	}
	return cut
}

// FreezedTranscript draws the settled entries. Its scope reads the committed
// entries by CommitRev, so a stream delta never rebuilds it.
type FreezedTranscript struct{ State *TranscriptState }

// Render implements ranch.Component.
func (f *FreezedTranscript) Render() ranch.Element {
	view := ranch.UseEqual(f.State.Store, func(s *state.State) frozenView {
		cut := pendingCut(s.Entries)
		return frozenView{Rev: s.CommitRev, List: s.Entries[:cut]}
	}, func(a, b frozenView) bool { return a.Rev == b.Rev })
	return f.State.rowList(view.List, false)
}

// StreamingTranscript draws the running turn's pending entries. Its scope
// reads the tail by StreamRev, so it rebuilds on each delta without touching
// the frozen half.
type StreamingTranscript struct{ State *TranscriptState }

// Render implements ranch.Component.
func (s *StreamingTranscript) Render() ranch.Element {
	view := ranch.UseEqual(s.State.Store, func(st *state.State) liveView {
		cut := pendingCut(st.Entries)
		return liveView{Rev: st.StreamRev, List: st.Entries[cut:]}
	}, func(a, b liveView) bool { return a.Rev == b.Rev })
	if len(view.List) == 0 {
		return nil
	}
	return s.State.rowList(view.List, true)
}

// rows builds one retained scope per entry, keyed by identity and revision.
// The palette and width are read inside each row scope, so a theme or resize
// rebuilds rows without rebuilding the list around them.
func (s *TranscriptState) rowList(list []state.Entry, animate bool) ranch.Element {
	return ranch.For(list, entryKey, func(entry state.Entry) ranch.Element {
		colors := uikit.UseColors()
		width := max(ranch.TerminalSize().Width-2, 1)
		row := s.row(entry, colors, width, animate)
		if row == nil {
			return ranch.Box{}
		}
		return ranch.Box{Style: ranch.BoxStyle{Margin: ranch.Padding{Bottom: 1}}, Children: []ranch.Element{row}}
	})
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
	r.md.Colors, r.md.Width, r.md.Animate = r.colors, max(r.width-2, 1), false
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
