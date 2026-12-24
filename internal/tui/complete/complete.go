// Package complete finds the /command, @mention, or $skill token under the
// composer caret and offers matching items for it.
package complete

import (
	"strings"

	"github.com/bluespada/ranch"
)

// Kind names the trigger of a completion token: /command, @file, or $skill.
type Kind uint8

const (
	KindCommand Kind = iota
	KindFile
	KindSkill
)

// Completion is one suggestion: the value inserted into the draft, the label
// the menu draws, an optional argument hint, a short description, and the
// category the menu groups it under.
type Completion struct {
	Value       string
	Label       string
	Args        string
	Description string
	Category    string
}

// Match is the token under the caret. Start and End are rune offsets into the
// draft covering the trigger and the text typed so far; Prefix is the text
// after the trigger. Items hold values without the trigger.
type Match struct {
	Kind   Kind
	Start  int
	End    int
	Prefix string
	Items  []Completion
}

// Sources are the items a draft can complete from. Item values carry no
// trigger; the label may, and is what the menu draws.
type Sources struct {
	Commands []Completion
	Skills   []Completion
	// Files lists paths under query; nil disables @mentions.
	Files func(query string) []Completion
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
	var kind Kind
	var prefix string
	switch {
	case strings.HasPrefix(token, "/") && lineIsSpace(runes, start):
		kind, prefix = KindCommand, strings.TrimPrefix(before, "/")
	case strings.HasPrefix(token, "@"):
		kind, prefix = KindFile, strings.TrimPrefix(before, "@")
	case strings.HasPrefix(token, "$"):
		kind, prefix = KindSkill, strings.TrimPrefix(before, "$")
	default:
		return Match{}, false
	}
	var items []Completion
	if kind == KindFile {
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
func Trigger(kind Kind) string {
	switch kind {
	case KindCommand:
		return "/"
	case KindFile:
		return "@"
	case KindSkill:
		return "$"
	}
	return ""
}

// Apply replaces the token at start..end with trigger and value and returns
// the new draft and caret. It appends a space unless the value ends in a
// slash, so an accepted directory keeps completing.
func Apply(draft string, start, end int, kind Kind, value string) (string, ranch.InputCursor) {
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

func (s Sources) items(kind Kind) []Completion {
	switch kind {
	case KindCommand:
		return s.Commands
	case KindSkill:
		return s.Skills
	}
	return nil
}

// filter keeps items whose value or label starts with prefix, ignoring case.
func filter(items []Completion, prefix string) []Completion {
	if len(items) == 0 {
		return nil
	}
	lower := strings.ToLower(prefix)
	out := make([]Completion, 0, len(items))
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
