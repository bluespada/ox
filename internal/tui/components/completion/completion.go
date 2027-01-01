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
	// SigilArg opens the argument source of the slash command named in
	// Query.Command, such as /model or /effort.
	SigilArg Sigil = ' '
)

// Item is one completion candidate. Value is the token inserted into the
// prompt, including its sigil; Detail is the short hint shown beside it.
type Item struct {
	Value  string
	Detail string
}

// Query is the completion token under the caret. Command names the slash
// command whose argument is being completed when Sigil is SigilArg.
type Query struct {
	Sigil   Sigil
	Command string
	// Sub is the token before Text for two-token commands such as
	// /mcp reconnect <server>. Empty for single-argument commands.
	Sub   string
	Text  string
	Start int
	End   int
}

// Source returns the candidates for one sigil.
type Source interface {
	Sigil() Sigil
	Complete(text string) []Item
}

// ArgSource is a source that completes a slash command's argument and needs
// the whole query to know which command asked.
type ArgSource interface {
	Source
	CompleteArg(Query) []Item
}

// ArgFunc adapts a function to an ArgSource.
type ArgFunc struct {
	sigil    Sigil
	complete func(Query) []Item
	ranked   bool
}

// NewArgFunc returns an ArgSource backed by complete.
func NewArgFunc(sigil Sigil, complete func(Query) []Item) *ArgFunc {
	return &ArgFunc{sigil: sigil, complete: complete}
}

// NewRankedArgFunc returns an ArgSource whose candidates are already ordered,
// such as a fuzzy ranking; the registry keeps that order.
func NewRankedArgFunc(sigil Sigil, complete func(Query) []Item) *ArgFunc {
	return &ArgFunc{sigil: sigil, complete: complete, ranked: true}
}

// Sigil implements Source.
func (f *ArgFunc) Sigil() Sigil { return f.sigil }

// Ranked reports whether the registry should keep the source order.
func (f *ArgFunc) Ranked() bool { return f.ranked }

// Complete implements Source.
func (f *ArgFunc) Complete(string) []Item { return nil }

// CompleteArg implements ArgSource.
func (f *ArgFunc) CompleteArg(query Query) []Item {
	if f.complete == nil {
		return nil
	}
	return f.complete(query)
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

// State is the shared completion picker state. Open tracks whether the menu
// is showing, so key handling can bind Escape to the menu without guessing
// from the candidate list. The composer drives the query through its draft and
// caret, the menu reads the candidates and selection.
type State struct {
	Open     bool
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
	var items []Item
	if arg, ok := source.(ArgSource); ok && query.Sigil == SigilArg {
		items = arg.CompleteArg(query)
	} else {
		items = source.Complete(query.Text)
	}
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
// whitespace. Slash commands only open at the draft start; an argument slot
// after a slash command reports SigilArg with the command name in Command.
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
		if command, ok := commandArg(draft, cursor); ok {
			return command, true
		}
		return Query{}, false
	}
	// A $skill token may start inside a word: the highlighter accepts $ after
	// any byte, so the last $ in the token wins over the token's first byte.
	if i := strings.LastIndexByte(draft[start:end], '$'); i >= 0 {
		at := start + i
		return Query{Sigil: SigilSkill, Text: draft[at+1 : end], Start: at, End: end}, true
	}
	sigil, ok := sigilAt(draft[start])
	if !ok {
		if command, ok := commandArg(draft, cursor); ok {
			return command, true
		}
		return Query{}, false
	}
	if sigil == SigilCommand && start != 0 {
		return Query{}, false
	}
	return Query{Sigil: sigil, Text: draft[start+1 : end], Start: start, End: end}, true
}

// ArgCommands are the slash commands whose first argument completes from a
// source instead of a local list.
var ArgCommands = []string{"/model", "/effort", "/mcp"}

// commandArg reports the completion query for the first argument of a slash
// command on the draft's first line. A bare command name with a trailing
// space opens the slot with an empty Text.
func commandArg(draft string, cursor ranch.InputCursor) (Query, bool) {
	line := draft
	if nl := strings.IndexByte(draft, '\n'); nl >= 0 {
		line = draft[:nl]
	}
	fields := strings.SplitN(line, " ", 2)
	for _, name := range ArgCommands {
		if fields[0] != name {
			continue
		}
		space := len(name)
		if len(line) < space || line[space] != ' ' {
			return Query{}, false
		}
		argStart := space + 1
		end := cursorOffset(draft, cursor)
		if end < argStart {
			return Query{}, false
		}
		text := draft[argStart:min(end, len(line))]
		if name == "/mcp" {
			if sub, rest, ok := strings.Cut(text, " "); ok {
				if strings.ContainsAny(rest, " \t\n") {
					return Query{}, false
				}
				start := argStart + len(sub) + 1
				return Query{Sigil: SigilArg, Command: name, Sub: sub, Text: rest, Start: start, End: min(end, len(line))}, true
			}
			if strings.ContainsAny(text, " \t\n") {
				return Query{}, false
			}
			return Query{Sigil: SigilArg, Command: name, Text: text, Start: argStart, End: min(end, len(line))}, true
		}
		if strings.ContainsAny(text, " \t\n") {
			return Query{}, false
		}
		return Query{Sigil: SigilArg, Command: name, Text: text, Start: argStart, End: min(end, len(line))}, true
	}
	return Query{}, false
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
