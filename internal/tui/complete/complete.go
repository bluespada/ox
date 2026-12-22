// Package complete finds the /command, @mention, or $skill token under the
// composer caret and offers matching items for it.
package complete

import (
	"strings"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tui/state"
)

// Match is the token under the caret. Start and End are rune offsets into the
// draft covering the trigger and the text typed so far; Prefix is the text
// after the trigger. Items hold values without the trigger.
type Match struct {
	Kind   state.MenuKind
	Start  int
	End    int
	Prefix string
	Items  []state.Completion
}

// Sources are the items a draft can complete from. Item values carry no
// trigger; the label may, and is what the menu draws.
type Sources struct {
	Commands []state.Completion
	Skills   []state.Completion
	// Files lists paths under query; nil disables @mentions.
	Files func(query string) []state.Completion
}

// Detect returns the token under cursor and its suggestions. It reports false
// when the caret is not in a completable token or nothing matches.
func Detect(sources Sources, draft string, cursor ranch.InputCursor) (Match, bool) {
	runes := []rune(draft)
	offset := offsetAt(runes, cursor)
	start, end := tokenBounds(runes, offset)
	if start == end {
		return Match{}, false
	}
	token := string(runes[start:end])
	before := string(runes[start:offset])
	var kind state.MenuKind
	var prefix string
	switch {
	case strings.HasPrefix(token, "/") && lineIsSpace(runes, start):
		kind, prefix = state.KindCommand, strings.TrimPrefix(before, "/")
	case strings.HasPrefix(token, "@"):
		kind, prefix = state.KindFile, strings.TrimPrefix(before, "@")
	case strings.HasPrefix(token, "$"):
		kind, prefix = state.KindSkill, strings.TrimPrefix(before, "$")
	default:
		return Match{}, false
	}
	var items []state.Completion
	if kind == state.KindFile {
		if sources.Files == nil {
			return Match{}, false
		}
		items = sources.Files(prefix)
	} else {
		items = filter(sources.items(kind), prefix)
	}
	if len(items) == 0 {
		return Match{}, false
	}
	return Match{Kind: kind, Start: start, End: end, Prefix: prefix, Items: items}, true
}

// Trigger returns the sigil that opens a kind of token.
func Trigger(kind state.MenuKind) string {
	switch kind {
	case state.KindCommand:
		return "/"
	case state.KindFile:
		return "@"
	case state.KindSkill:
		return "$"
	}
	return ""
}

// Apply replaces the token at start..end with trigger and value and returns
// the new draft and caret. It appends a space unless the value ends in a
// slash, so an accepted directory keeps completing.
func Apply(draft string, start, end int, kind state.MenuKind, value string) (string, ranch.InputCursor) {
	runes := []rune(draft)
	if start < 0 || start > len(runes) || end < start || end > len(runes) {
		return draft, ranch.InputCursor{}
	}
	insert := []rune(Trigger(kind) + value)
	caret := start + len(insert)
	// A space separates the value from what follows, unless one is already
	// there or the value is a directory that keeps completing.
	if !strings.HasSuffix(value, "/") && (end == len(runes) || runes[end] != ' ') {
		insert = append(insert, ' ')
		caret++
	}
	out := make([]rune, 0, len(runes)-(end-start)+len(insert))
	out = append(out, runes[:start]...)
	out = append(out, insert...)
	out = append(out, runes[end:]...)
	return string(out), cursorAt(out, caret)
}

func (s Sources) items(kind state.MenuKind) []state.Completion {
	switch kind {
	case state.KindCommand:
		return s.Commands
	case state.KindSkill:
		return s.Skills
	}
	return nil
}

// filter keeps items whose value or label starts with prefix, ignoring case.
func filter(items []state.Completion, prefix string) []state.Completion {
	if len(items) == 0 {
		return nil
	}
	lower := strings.ToLower(prefix)
	out := make([]state.Completion, 0, len(items))
	for _, item := range items {
		if strings.HasPrefix(strings.ToLower(item.Value), lower) || strings.HasPrefix(strings.ToLower(item.Label), lower) {
			out = append(out, item)
		}
	}
	return out
}

// offsetAt converts a caret position into a rune offset, clamping out-of-range
// rows and columns the way the input engine does.
func offsetAt(runes []rune, cursor ranch.InputCursor) int {
	y := max(cursor.Y, 0)
	x := max(cursor.X, 0)
	line := 0
	offset := 0
	for offset < len(runes) && line < y {
		if runes[offset] == '\n' {
			line++
		}
		offset++
	}
	lineEnd := offset
	for lineEnd < len(runes) && runes[lineEnd] != '\n' {
		lineEnd++
	}
	return min(offset+x, lineEnd)
}

// tokenBounds walks back from offset to whitespace and forward to whitespace,
// so the token is the one the caret edits.
func tokenBounds(runes []rune, offset int) (int, int) {
	start := offset
	for start > 0 && !isSpace(runes[start-1]) {
		start--
	}
	end := offset
	for end < len(runes) && !isSpace(runes[end]) {
		end++
	}
	return start, end
}

// lineIsSpace reports whether only whitespace precedes start on its line, so a
// slash command only completes at the start of a line.
func lineIsSpace(runes []rune, start int) bool {
	for i := start - 1; i >= 0 && runes[i] != '\n'; i-- {
		if !isSpace(runes[i]) {
			return false
		}
	}
	return true
}

func isSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' }

// cursorAt maps a rune offset back to a caret position.
func cursorAt(runes []rune, offset int) ranch.InputCursor {
	offset = min(max(offset, 0), len(runes))
	var cursor ranch.InputCursor
	for i := 0; i < offset; i++ {
		if runes[i] == '\n' {
			cursor.Y++
			cursor.X = 0
			continue
		}
		cursor.X++
	}
	return cursor
}
