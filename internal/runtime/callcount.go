package runtime

import "unicode"

// countToolCalls estimates how many tool calls code makes by scanning it for
// registered tool names followed by "(". Strings and comments are skipped.
// The count is deterministic for a given script; loops are counted once, so
// the output budget also clamps every call to what remains.
func countToolCalls(code string, registry *FunctionRegistry) int {
	if registry == nil {
		return 1
	}
	names := map[string]struct{}{}
	for _, tool := range registry.List() {
		names[tool.Definition().Name] = struct{}{}
	}
	count := 0
	for index := 0; index < len(code); {
		ch := code[index]
		switch {
		case ch == '/' && index+1 < len(code) && code[index+1] == '/':
			index += 2
			for index < len(code) && code[index] != '\n' {
				index++
			}
		case ch == '/' && index+1 < len(code) && code[index+1] == '*':
			index += 2
			for index+1 < len(code) && !(code[index] == '*' && code[index+1] == '/') {
				index++
			}
			if index+1 < len(code) {
				index += 2
			}
		case ch == '"' || ch == '\'' || ch == '`':
			index++
			for index < len(code) {
				if code[index] == '\\' {
					index += 2
					continue
				}
				if code[index] == ch {
					index++
					break
				}
				index++
			}
		case isIdentifierStart(rune(ch)):
			start := index
			index++
			for index < len(code) && isIdentifierPart(rune(code[index])) {
				index++
			}
			if _, ok := names[code[start:index]]; !ok {
				continue
			}
			next := index
			for next < len(code) && (code[next] == ' ' || code[next] == '\t' || code[next] == '\n' || code[next] == '\r') {
				next++
			}
			if next < len(code) && code[next] == '(' {
				count++
			}
		default:
			index++
		}
	}
	if count == 0 {
		return 1
	}
	return count
}

func isIdentifierStart(ch rune) bool {
	return ch == '_' || ch == '$' || unicode.IsLetter(ch)
}

func isIdentifierPart(ch rune) bool {
	return ch == '_' || ch == '$' || unicode.IsLetter(ch) || unicode.IsDigit(ch)
}
