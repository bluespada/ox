// Package completion offers context completions for the prompt: sigil
// triggered sources (/command, @mention, $skill, #channel) and the popup menu
// that lists the matches.
package completion

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/bluespada/ranch"
)

// Sigil is the character that opens a completion source.
type Sigil byte

const (
	// SigilCommand opens the slash-command source at the start of the prompt.
	SigilCommand Sigil = '/'
	// SigilMention opens the mention source.
	SigilMention Sigil = '@'
	// SigilSkill opens the skill source.
	SigilSkill Sigil = '$'
	// SigilChannel opens the channel mention source.
	SigilChannel Sigil = '#'
)

// Item is one completion candidate. Value is the token inserted into the
// prompt, including its sigil; Detail is the short hint shown beside it.
type Item struct {
	Value  string
	Detail string
}

// Query is the completion token under the caret.
type Query struct {
	Sigil Sigil
	Text  string
	Start int
	End   int
}

// Source returns the candidates for one sigil.
type Source interface {
	Sigil() Sigil
	Complete(text string) []Item
}

// Ranked marks a source that returns its candidates already ordered, such as
// a fuzzy search ranking. The registry keeps that order instead of sorting by
// value.
type Ranked interface {
	Ranked() bool
}

// Static is a fixed source filtered by prefix.
type Static struct {
	sigil Sigil
	items []Item
}

// NewStatic returns a source of fixed candidates.
func NewStatic(sigil Sigil, items ...Item) *Static {
	return &Static{sigil: sigil, items: append([]Item(nil), items...)}
}

// Sigil implements Source.
func (s *Static) Sigil() Sigil { return s.sigil }

// Complete implements Source.
func (s *Static) Complete(text string) []Item {
	query := strings.ToLower(strings.TrimPrefix(text, string(s.sigil)))
	items := make([]Item, 0, len(s.items))
	for _, item := range s.items {
		name := strings.TrimPrefix(item.Value, string(s.sigil))
		if strings.HasPrefix(strings.ToLower(name), query) {
			items = append(items, item)
		}
	}
	return items
}

// Func adapts a function to a Source, which suits stubbed sources.
type Func struct {
	sigil    Sigil
	complete func(string) []Item
	ranked   bool
}

// NewFunc returns a source backed by complete.
func NewFunc(sigil Sigil, complete func(string) []Item) *Func {
	return &Func{sigil: sigil, complete: complete}
}

// NewRankedFunc returns a source whose candidates are already ranked. The
// registry keeps their order instead of sorting them by value.
func NewRankedFunc(sigil Sigil, complete func(string) []Item) *Func {
	return &Func{sigil: sigil, complete: complete, ranked: true}
}

// Sigil implements Source.
func (f *Func) Sigil() Sigil { return f.sigil }

// Ranked reports whether the registry should keep the source order.
func (f *Func) Ranked() bool { return f.ranked }

// Complete implements Source.
func (f *Func) Complete(text string) []Item {
	if f.complete == nil {
		return nil
	}
	return f.complete(text)
}

// State is the shared completion picker state. The composer drives the query
// through its draft and caret, the menu reads the candidates and selection.
type State struct {
	Query    Query
	Items    []Item
	Selected int
}

// Registry maps sigils to sources.
type Registry struct {
	sources map[Sigil]Source
}

// NewRegistry returns a registry over the given sources.
func NewRegistry(sources ...Source) *Registry {
	registry := &Registry{sources: make(map[Sigil]Source, len(sources))}
	for _, source := range sources {
		if source != nil {
			registry.sources[source.Sigil()] = source
		}
	}
	return registry
}

// Complete reports the candidates for query. It returns nil when the sigil has
// no source.
func (r *Registry) Complete(query Query) []Item {
	if r == nil {
		return nil
	}
	source, ok := r.sources[query.Sigil]
	if !ok {
		return nil
	}
	items := source.Complete(query.Text)
	if ranked, ok := source.(Ranked); !ok || !ranked.Ranked() {
		sort.SliceStable(items, func(i, j int) bool {
			left, right := strings.ToLower(items[i].Value), strings.ToLower(items[j].Value)
			if left == right {
				return items[i].Value < items[j].Value
			}
			return left < right
		})
	}
	return items
}

// Detect reports the completion token ending at cursor. A token starts at the
// draft start or after whitespace, begins with a known sigil, and holds no
// whitespace. Slash commands only open at the draft start.
func Detect(draft string, cursor ranch.InputCursor) (Query, bool) {
	end := cursorOffset(draft, cursor)
	start := end
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(draft[:start])
		if r == ' ' || r == '\n' || r == '\t' {
			break
		}
		start -= size
	}
	if start == end {
		return Query{}, false
	}
	sigil, ok := sigilAt(draft[start])
	if !ok {
		return Query{}, false
	}
	if sigil == SigilCommand && start != 0 {
		return Query{}, false
	}
	return Query{Sigil: sigil, Text: draft[start+1 : end], Start: start, End: end}, true
}

func sigilAt(b byte) (Sigil, bool) {
	switch Sigil(b) {
	case SigilCommand, SigilMention, SigilSkill, SigilChannel:
		return Sigil(b), true
	}
	return 0, false
}

// cursorOffset converts the input caret to a byte offset in draft.
func cursorOffset(draft string, cursor ranch.InputCursor) int {
	offset := 0
	for line := 0; line < cursor.Y && offset < len(draft); line++ {
		end := strings.IndexByte(draft[offset:], '\n')
		if end < 0 {
			return len(draft)
		}
		offset += end + 1
	}
	end := strings.IndexByte(draft[offset:], '\n')
	lineEnd := len(draft)
	if end >= 0 {
		lineEnd = offset + end
	}
	column := 0
	for column < cursor.X && offset < lineEnd {
		_, size := utf8.DecodeRuneInString(draft[offset:lineEnd])
		offset += size
		column++
	}
	return offset
}
