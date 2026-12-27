// Package sigils locates completion sigil tokens inside rendered text.
package sigils

import (
	"sort"
	"unicode"
	"unicode/utf8"
)

// Range is one byte range [Start, End) of a token in a line.
type Range struct {
	Start int
	End   int
}

// Dollar reports the byte ranges of every $name token in line. A token starts
// with '$' followed by one or more letters, digits, '-', '_', or '.'.
func Dollar(line string) []Range {
	return scan(line, '$', nameRune, false)
}

// Mention reports the byte ranges of every @path token in line. The '@' must
// start the line or follow whitespace, and the path holds one or more letters,
// digits, '-', '_', '.', or '/'.
func Mention(line string) []Range {
	return scan(line, '@', pathRune, true)
}

// Tokens reports every $name and @path token in line, ordered by position.
func Tokens(line string) []Range {
	ranges := append(Dollar(line), Mention(line)...)
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].Start < ranges[j].Start })
	return ranges
}

func scan(line string, sigil byte, valid func(rune) bool, boundary bool) []Range {
	var ranges []Range
	for i := 0; i < len(line); {
		if line[i] != sigil || boundary && i > 0 && !whitespace(line[i-1]) {
			_, size := utf8.DecodeRuneInString(line[i:])
			i += size
			continue
		}
		end := i + 1
		for end < len(line) {
			r, size := utf8.DecodeRuneInString(line[end:])
			if !valid(r) {
				break
			}
			end += size
		}
		if end == i+1 {
			i++
			continue
		}
		ranges = append(ranges, Range{Start: i, End: end})
		i = end
	}
	return ranges
}

func whitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n'
}

func nameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.'
}

func pathRune(r rune) bool {
	return nameRune(r) || r == '/'
}
