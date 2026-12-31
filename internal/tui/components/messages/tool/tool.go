// Package tool renders tool call rows.
package tool

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
)

// CodemodeName is the model-facing tool whose row lists the functions its
// script invokes instead of naming the tool itself.
const CodemodeName = "codemode"

// Input is one tool call row.
type Input struct {
	Name      string
	Args      string
	Text      string
	Running   bool
	Failed    bool
	Canceled  bool
	Expanded  bool
	Renderers *Registry
	// Calls holds the calls a grouped row ran, in order. Nil renders the row
	// as one call named by Name and Args.
	Calls []Call
}

// Call is one tool call inside a grouped row.
type Call struct {
	Name       string
	Args       string
	Text       string
	Running    bool
	Failed     bool
	Canceled   bool
	DurationMs int64
}

// Render draws one tool call row. Collapsed, the row is a single line: a
// state-colored bullet, the tool title in bold, its arguments muted, a state
// suffix, and the Ctrl+O hint. Expanded adds the call's body behind a dim
// left bar.
func Render(in Input, colors *uikit.Colors) ranch.Element {
	header := headerSpans(in, colors)
	header = append(header, stateSpans(in, colors)...)
	header = append(header, ranch.Span{Text: hint(in.Expanded), Style: ranch.TextStyle{Color: colors.Dim}})
	content := []ranch.Element{ranch.Spans{Lines: [][]ranch.Span{header}, Wrap: true}}
	if in.Expanded {
		if body := in.body(colors); body != nil {
			content = append(content, body)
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

// registry returns the renderer registry the row reads, falling back to the
// built-in one when the caller supplies none.
func (in Input) registry() *Registry {
	if in.Renderers != nil {
		return in.Renderers
	}
	return DefaultRegistry()
}

// headerSpans returns the runs shown after the bullet: the registered
// renderer's output when the tool has one, otherwise the generic display name.
func headerSpans(in Input, colors *uikit.Colors) []ranch.Span {
	if len(in.Calls) > 0 {
		return callGroupSpans(in, colors)
	}
	if renderer, ok := in.registry().Lookup(in.Name); ok && renderer.Call != nil {
		if spans := renderer.Call(in.renderContext(colors), json.RawMessage(in.Args)); len(spans) > 0 {
			return spans
		}
	}
	return []ranch.Span{{Text: Calls(in), Style: ranch.TextStyle{Color: colors.Foreground, Bold: true}}}
}

// callGroupSpans draws "Running Shell ls" while a call still runs and
// "Ran Shell, Read" once the row finished, naming each call once.
func callGroupSpans(in Input, colors *uikit.Colors) []ranch.Span {
	word := "Ran"
	if in.Running {
		word = "Running"
	}
	calls := visibleCalls(in.Calls)
	spans := []ranch.Span{{Text: word, Style: ranch.TextStyle{Color: colors.Muted}}}
	if len(calls) == 1 {
		call := calls[0]
		spans = append(spans, ranch.Span{Text: " ", Style: ranch.TextStyle{Color: colors.Muted}})
		spans = append(spans, callSpansFor(in.registry(), in.renderContext(colors), call.Name, call.Args)...)
		return spans
	}
	spans = append(spans, ranch.Span{Text: " " + strings.Join(callNames(calls), ", "), Style: ranch.TextStyle{Color: colors.Foreground, Bold: true}})
	if added, removed, ok := diffTotals(calls); ok {
		if added > 0 {
			spans = append(spans, ranch.Span{Text: " +" + strconv.Itoa(added), Style: ranch.TextStyle{Color: colors.Success}})
		}
		if removed > 0 {
			spans = append(spans, ranch.Span{Text: " -" + strconv.Itoa(removed), Style: ranch.TextStyle{Color: colors.Danger}})
		}
	}
	return spans
}

// callSpansFor draws one call's title and argument through its renderer,
// falling back to the generic display name.
func callSpansFor(registry *Registry, rc RenderContext, name, args string) []ranch.Span {
	if renderer, ok := registry.Lookup(name); ok && renderer.Call != nil {
		if spans := renderer.Call(rc, json.RawMessage(args)); len(spans) > 0 {
			return spans
		}
	}
	if name == "" {
		return []ranch.Span{{Text: "Tool", Style: ranch.TextStyle{Color: rc.Colors.Foreground, Bold: true}}}
	}
	return []ranch.Span{{Text: DisplayCall(name), Style: ranch.TextStyle{Color: rc.Colors.Foreground, Bold: true}}}
}

// visibleCalls drops the codemode wrapper call from a group, so the header
// names the functions the script ran. When only the wrapper ran it stays.
func visibleCalls(calls []Call) []Call {
	inner := make([]Call, 0, len(calls))
	for _, call := range calls {
		if call.Name == CodemodeName {
			continue
		}
		inner = append(inner, call)
	}
	if len(inner) == 0 {
		return calls
	}
	return inner
}

// callNames lists the calls' display names once each, in first-appearance
// order.
func callNames(calls []Call) []string {
	seen := map[string]bool{}
	names := make([]string, 0, len(calls))
	for _, call := range calls {
		if seen[call.Name] {
			continue
		}
		seen[call.Name] = true
		names = append(names, DisplayCall(call.Name))
	}
	return names
}

// diffTotals sums the lines the row's calls added and removed, ok false when
// no call changes a file.
func diffTotals(calls []Call) (added, removed int, ok bool) {
	for _, call := range calls {
		a, r, changed := callDiff(call.Name, call.Args)
		if !changed {
			continue
		}
		ok = true
		added += a
		removed += r
	}
	return added, removed, ok
}

// stateSpans returns the suffix that marks a failed or canceled call, or nil
// while the call is healthy.
func stateSpans(in Input, colors *uikit.Colors) []ranch.Span {
	switch {
	case in.Failed:
		return []ranch.Span{{Text: " failed", Style: ranch.TextStyle{Color: colors.Danger, Bold: true}}}
	case in.Canceled:
		return []ranch.Span{{Text: " canceled", Style: ranch.TextStyle{Color: colors.Warning, Bold: true}}}
	}
	return nil
}

// hint returns the Ctrl+O hint for the row's expanded state.
func hint(expanded bool) string {
	if expanded {
		return " (ctrl+o to collapse)"
	}
	return " (ctrl+o to expand)"
}

// renderContext builds the context handed to a registered renderer.
func (in Input) renderContext(colors *uikit.Colors) RenderContext {
	return RenderContext{Colors: colors, Registry: in.registry()}
}

// Gutter returns the row's bullet: red after a failure, warning after a
// cancel, the success color once the call finished, and the regular foreground
// while it is still running, where the prefix pulse animates it.
func Gutter(in Input, colors *uikit.Colors) ranch.Element {
	color := colors.Foreground
	switch {
	case in.Failed:
		color = colors.Danger
	case in.Canceled:
		color = colors.Warning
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
	if name == CodemodeName {
		if label := codemodeLabel(in.Args, in.registry()); label != "" {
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
func codemodeLabel(args string, renderers *Registry) string {
	calls := codemodeCalls(codemodeCode(args), renderers)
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

// codemodeCalls scans JavaScript code for calls to the registered functions,
// skipping comments and strings, and reports each invoked function once in
// first-appearance order.
func codemodeCalls(code string, renderers *Registry) []string {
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
			if !renderers.Has(name) || seen[name] {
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

// body returns the expanded content under the header: one tree line per call
// for a grouped row, otherwise the registered renderer's body, otherwise the
// raw arguments and result.
func (in Input) body(colors *uikit.Colors) ranch.Element {
	children := in.callBody(colors)
	if children == nil {
		children = in.bodyElements(colors)
	}
	if len(children) == 0 {
		return nil
	}
	return ranch.Box{
		Style: ranch.BoxStyle{
			Flex:    ranch.StyleFlexCol,
			Padding: ranch.Padding{Left: 1},
		},
		Children: children,
	}
}

// callBody draws one tree line per call, "├" for every call but the last and
// "└" for it, with the call's stats and duration.
func (in Input) callBody(colors *uikit.Colors) []ranch.Element {
	if len(in.Calls) == 0 {
		return nil
	}
	out := make([]ranch.Element, 0, len(in.Calls))
	for i, call := range in.Calls {
		glyph := "├"
		if i == len(in.Calls)-1 {
			glyph = "└"
		}
		spans := []ranch.Span{{Text: glyph + " ", Style: ranch.TextStyle{Color: colors.Dim}}}
		spans = append(spans, callSpansFor(in.registry(), in.renderContext(colors), call.Name, call.Args)...)
		spans = append(spans, callMetaSpans(call, colors)...)
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{spans}, Wrap: true})
	}
	return out
}

// callMetaSpans draws a call's diff stats or error and its duration in dim
// text.
func callMetaSpans(call Call, colors *uikit.Colors) []ranch.Span {
	var spans []ranch.Span
	if added, removed, ok := callDiff(call.Name, call.Args); ok {
		if added > 0 {
			spans = append(spans, ranch.Span{Text: " +" + strconv.Itoa(added), Style: ranch.TextStyle{Color: colors.Success}})
		}
		if removed > 0 {
			spans = append(spans, ranch.Span{Text: " -" + strconv.Itoa(removed), Style: ranch.TextStyle{Color: colors.Danger}})
		}
	}
	switch {
	case call.Failed && call.Text != "":
		spans = append(spans, ranch.Span{Text: " " + oneLine(call.Text), Style: ranch.TextStyle{Color: colors.Danger}})
	case call.Canceled:
		spans = append(spans, ranch.Span{Text: " canceled", Style: ranch.TextStyle{Color: colors.Warning}})
	}
	if call.DurationMs > 0 {
		spans = append(spans, ranch.Span{Text: " · " + FormatDuration(call.DurationMs), Style: ranch.TextStyle{Color: colors.Dim}})
	}
	return spans
}

// FormatDuration renders a call duration: "30ms" under a second, otherwise
// seconds with one decimal.
func FormatDuration(ms int64) string {
	if ms < 1000 {
		return strconv.FormatInt(ms, 10) + "ms"
	}
	return fmt.Sprintf("%.1fs", float64(ms)/1000)
}

// bodyElements returns the body lines from the registered result renderer, or
// the raw arguments and result text when the tool has none.
func (in Input) bodyElements(colors *uikit.Colors) []ranch.Element {
	if renderer, ok := in.registry().Lookup(in.Name); ok && renderer.Result != nil {
		if body := renderer.Result(in.renderContext(colors), json.RawMessage(in.Args), in.Text); len(body) > 0 {
			return body
		}
	}
	var elements []ranch.Element
	for _, detail := range Details(in) {
		elements = append(elements, ranch.Text{
			Style: ranch.TextStyle{Color: colors.Muted},
			Child: detail,
		})
	}
	return elements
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
