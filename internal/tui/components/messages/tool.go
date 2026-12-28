package messages

import (
	"encoding/json"
	"strings"
	"sync"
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

// renderTool renders one tool call row. Collapsed, the row is a single clipped
// line: "Ran" in bold white, the functions the call invokes in bold muted
// separated by ", ", a red " failed" suffix on error, and the Ctrl+O hint.
// Expanded adds the raw arguments and result wrapped under the header.
func renderTool(item Item, colors *uikit.Colors, expanded bool) ranch.Element {
	header := []ranch.Span{
		{Text: "Ran ", Style: ranch.TextStyle{Color: colors.Foreground, Bold: true}},
		{Text: toolCalls(item), Style: ranch.TextStyle{Color: colors.Muted, Bold: true}},
	}
	if item.Failed {
		header = append(header, ranch.Span{Text: " failed", Style: ranch.TextStyle{Color: colors.Danger, Bold: true}})
	}
	hint := " (ctrl+o to expand)"
	if expanded {
		hint = " (ctrl+o to collapse)"
	}
	header = append(header, ranch.Span{Text: hint, Style: ranch.TextStyle{Color: colors.Muted}})
	content := []ranch.Element{ranch.Spans{Lines: [][]ranch.Span{header}}}
	if expanded {
		for _, detail := range toolDetails(item) {
			content = append(content, ranch.Text{
				Style: ranch.TextStyle{Color: colors.Muted},
				Child: detail,
			})
		}
	}
	return &messageRow{
		prefixStyle: components.PrefixPulsating,
		prefix:      toolGutter(item, colors),
		content: ranch.Box{
			Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol},
			Children: content,
		},
		style:    colors.StreamStyle(),
		finished: !item.Running,
	}
}

// toolGutter returns the row's bullet: red after a failure, the success color
// once the call finished, and the regular foreground while it is still
// running, where the prefix pulse animates it.
func toolGutter(item Item, colors *uikit.Colors) ranch.Element {
	color := colors.Foreground
	switch {
	case item.Failed:
		color = colors.Danger
	case !item.Running:
		color = colors.Success
	}
	return components.Gutter{Glyph: "•", Color: color}
}

// toolCalls lists the functions the row calls, joined with ", ". A codemode
// row lists the functions its JavaScript code invokes; any other tool is named
// directly. A codemode label is parsed from its arguments once per distinct
// args string and reused, so a repaint never re-parses the call JSON.
func toolCalls(item Item) string {
	name := item.Name
	if name == "codemode" {
		if label := codemodeLabel(item.Args); label != "" {
			return label
		}
		return "Codemode"
	}
	if name == "" {
		return "Tool"
	}
	return displayCall(name)
}

// codemodeLabel returns the comma-joined display names of the functions the
// codemode arguments invoke, or "" when none are found. Results are cached
// per arguments string in a bounded map, so a repainted tool row never
// re-parses its JSON.
func codemodeLabel(args string) string {
	if label, ok := toolLabelCache.get(args); ok {
		return label
	}
	calls := codemodeCalls(codemodeCode(args))
	label := ""
	if len(calls) > 0 {
		for i, call := range calls {
			calls[i] = displayCall(call)
		}
		label = strings.Join(calls, ", ")
	}
	toolLabelCache.put(args, label)
	return label
}

// labelCache is a bounded map from a codemode args string to its label.
type labelCache struct {
	mu      sync.Mutex
	entries map[string]string
	order   []string
}

// toolLabelRetain bounds the cached codemode labels.
const toolLabelRetain = 256

var toolLabelCache = &labelCache{entries: map[string]string{}}

func (c *labelCache) get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	label, ok := c.entries[key]
	return label, ok
}

func (c *labelCache) put(key, label string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; exists {
		return
	}
	if len(c.order) >= toolLabelRetain {
		delete(c.entries, c.order[0])
		c.order = c.order[1:]
	}
	c.entries[key] = label
	c.order = append(c.order, key)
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

// displayCall formats a function name for the row in camel case:
// "edit_patch" reads "EditPatch" and "shell" reads "Shell".
func displayCall(name string) string {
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

// toolDetails returns the raw arguments and result lines the expanded row
// wraps under the header.
func toolDetails(item Item) []string {
	var details []string
	if item.Args != "" {
		details = append(details, item.Args)
	}
	if item.Text != "" {
		details = append(details, item.Text)
	}
	return details
}
