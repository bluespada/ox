// Package tool renders tool call rows.
package tool

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

// codemodeFunctions are the function names a codemode call can invoke, the
// registered tools bound as opcodes in the VM. The tool row lists the ones the
// call's code actually calls instead of showing the codemode tool itself.
var codemodeFunctions = map[string]bool{
	"edit":         true,
	"edit_patch":   true,
	"read":         true,
	"shell":        true,
	"shell_kill":   true,
	"shell_output": true,
	"tools_search": true,
	"write":        true,
}

// Input is one tool call row.
type Input struct {
	Name     string
	Args     string
	Text     string
	Running  bool
	Failed   bool
	Expanded bool
}

// Render draws one tool call row. Collapsed, the row is a single clipped line:
// "Ran" in bold white, the functions the call invokes in bold muted separated
// by ", ", a red " failed" suffix on error, and the Ctrl+O hint. Expanded adds
// the raw arguments and result wrapped under the header.
func Render(in Input, colors *uikit.Colors) ranch.Element {
	header := []ranch.Span{
		{Text: "Ran ", Style: ranch.TextStyle{Color: colors.Foreground, Bold: true}},
		{Text: Calls(in), Style: ranch.TextStyle{Color: colors.Muted, Bold: true}},
	}
	if in.Failed {
		header = append(header, ranch.Span{Text: " failed", Style: ranch.TextStyle{Color: colors.Danger, Bold: true}})
	}
	hint := " (ctrl+o to expand)"
	if in.Expanded {
		hint = " (ctrl+o to collapse)"
	}
	header = append(header, ranch.Span{Text: hint, Style: ranch.TextStyle{Color: colors.Muted}})
	content := []ranch.Element{ranch.Spans{Lines: [][]ranch.Span{header}, Wrap: true}}
	if in.Expanded {
		for _, detail := range Details(in) {
			content = append(content, ranch.Text{
				Style: ranch.TextStyle{Color: colors.Muted},
				Child: detail,
			})
		}
	}
	return components.MessageContent{
		PrefixStyle: components.PrefixPulsating,
		Prefix:      Gutter(in, colors),
		Content: ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol},
			Children: content,
		},
		Style:    colors.StreamStyle(),
		Finished: !in.Running,
	}
}

// Gutter returns the row's bullet: red after a failure, the success color once
// the call finished, and the regular foreground while it is still running,
// where the prefix pulse animates it.
func Gutter(in Input, colors *uikit.Colors) ranch.Element {
	color := colors.Foreground
	switch {
	case in.Failed:
		color = colors.Danger
	case !in.Running:
		color = colors.Success
	}
	return components.Gutter{Glyph: "•", Color: color}
}

// Calls lists the functions the row calls, joined with ", ". A codemode row
// lists the functions its JavaScript code invokes; any other tool is named
// directly.
func Calls(in Input) string {
	name := in.Name
	if name == "codemode" {
		if label := codemodeLabel(in.Args); label != "" {
			return label
		}
		return "Codemode"
	}
	if name == "" {
		return "Tool"
	}
	return DisplayCall(name)
}

// codemodeLabel returns the comma-joined display names of the functions the
// codemode arguments invoke, or "" when none are found.
func codemodeLabel(args string) string {
	calls := codemodeCalls(codemodeCode(args))
	if len(calls) == 0 {
		return ""
	}
	for i, call := range calls {
		calls[i] = DisplayCall(call)
	}
	return strings.Join(calls, ", ")
}

// codemodeCode returns the code argument of a codemode call, or "" when the
// arguments do not carry one.
func codemodeCode(args string) string {
	if args == "" {
		return ""
	}
	var parsed struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal([]byte(args), &parsed); err != nil {
		return ""
	}
	return parsed.Code
}

// codemodeCalls scans JavaScript code for calls to the codemode functions,
// skipping comments and strings, and reports each invoked function once in
// first-appearance order.
func codemodeCalls(code string) []string {
	var calls []string
	seen := map[string]bool{}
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
			for index+1 < len(code) && (code[index] != '*' || code[index+1] != '/') {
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
			name := code[start:index]
			if !codemodeFunctions[name] || seen[name] {
				continue
			}
			if start > 0 && code[start-1] == '.' {
				continue
			}
			next := index
			for next < len(code) && (code[next] == ' ' || code[next] == '\t' || code[next] == '\n' || code[next] == '\r') {
				next++
			}
			if next < len(code) && code[next] == '(' {
				seen[name] = true
				calls = append(calls, name)
			}
		default:
			index++
		}
	}
	return calls
}

func isIdentifierStart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r)
}

func isIdentifierPart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// DisplayCall formats a function name for the row in camel case: "edit_patch"
// reads "EditPatch" and "shell" reads "Shell".
func DisplayCall(name string) string {
	parts := strings.Split(name, "_")
	var out strings.Builder
	for _, part := range parts {
		if part == "" {
			continue
		}
		r, size := utf8.DecodeRuneInString(part)
		out.WriteRune(unicode.ToUpper(r))
		out.WriteString(part[size:])
	}
	return out.String()
}

// Details returns the raw arguments and result lines the expanded row wraps
// under the header.
func Details(in Input) []string {
	var details []string
	if in.Args != "" {
		details = append(details, in.Args)
	}
	if in.Text != "" {
		details = append(details, in.Text)
	}
	return details
}
