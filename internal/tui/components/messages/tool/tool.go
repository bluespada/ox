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
	content := []ranch.Element{ranch.Box{
		Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow, Gap: 1},
		Children: []ranch.Element{
			ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Shrink: 1},
				Children: []ranch.Element{lineOf(header)},
			},
			ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Shrink: 0},
				Children: []ranch.Element{ranch.Text{Style: ranch.TextStyle{Color: colors.Dim}, Child: strings.TrimSpace(hint(in.Expanded))}},
			},
		},
	}}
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
	if len(in.Calls) > 0 || in.Name == CodemodeName {
		return callGroupSpans(in, colors)
	}
	if renderer, ok := in.registry().Lookup(in.Name); ok && renderer.Call != nil {
		if spans := renderer.Call(View(colors), json.RawMessage(in.Args)); len(spans) > 0 {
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
	calls := groupCalls(in)
	spans := []ranch.Span{
		{Text: word, Style: ranch.TextStyle{Color: colors.Muted}},
		{Text: " " + strings.Join(callNames(calls), ", "), Style: ranch.TextStyle{Color: colors.Foreground, Bold: true}},
	}
	if len(calls) > 1 {
		spans = append(spans, ranch.Span{Text: fmt.Sprintf(" · %d calls", len(calls)), Style: ranch.TextStyle{Color: colors.Dim}})
	}
	return spans
}

// groupCalls returns the calls the header names: the grouped calls when the
// row carries a group, otherwise the functions the codemode script invokes as
// bare calls, so a replayed row names them without their arguments. A row with
// no calls of its own still names its tool.
func groupCalls(in Input) []Call {
	if len(in.Calls) > 0 {
		return visibleCalls(in.Calls)
	}
	if in.Name == CodemodeName {
		if calls := recordedCalls(in.Text); len(calls) > 0 {
			return calls
		}
		var calls []Call
		for _, name := range codemodeCalls(codemodeCode(in.Args), in.registry()) {
			calls = append(calls, Call{Name: name})
		}
		if len(calls) > 0 {
			return calls
		}
	}
	return []Call{{Name: in.Name}}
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
	calls := visibleCalls(in.Calls)
	if len(calls) == 0 && in.Name == CodemodeName {
		calls = replayCalls(in, colors)
	}
	children := childrenOf(in, colors, calls)
	if children == nil {
		children = in.bodyElements(colors)
	}
	if len(children) == 0 {
		return nil
	}
	return ranch.Box{
		Style:    ranch.BoxStyle{Flex: ranch.StyleFlexCol},
		Children: children,
	}
}

// replayCalls returns the nested calls a codemode row ran. A live row carries
// them in Calls; a stored transcript carries them in the result JSON, and an
// older transcript without them falls back to the names the script invokes.
func replayCalls(in Input, colors *uikit.Colors) []Call {
	if calls := recordedCalls(in.Text); len(calls) > 0 {
		return calls
	}
	names := codemodeCalls(codemodeCode(in.Args), in.registry())
	if len(names) < 2 {
		return nil
	}
	calls := make([]Call, 0, len(names))
	for _, name := range names {
		calls = append(calls, Call{Name: name})
	}
	return calls
}

// recordedCalls reads the nested calls codemode returns alongside its result.
func recordedCalls(text string) []Call {
	var parsed struct {
		Calls []struct {
			Name       string          `json:"name"`
			Arguments  json.RawMessage `json:"arguments"`
			Result     string          `json:"result"`
			Error      string          `json:"error"`
			Canceled   bool            `json:"canceled"`
			DurationMs int64           `json:"durationMs"`
		} `json:"calls"`
	}
	if json.Unmarshal([]byte(text), &parsed) != nil || len(parsed.Calls) == 0 {
		return nil
	}
	calls := make([]Call, 0, len(parsed.Calls))
	for _, call := range parsed.Calls {
		calls = append(calls, Call{
			Name:       call.Name,
			Args:       string(call.Arguments),
			Text:       call.Result,
			Failed:     call.Error != "",
			Canceled:   call.Canceled,
			DurationMs: call.DurationMs,
		})
		if call.Error != "" {
			calls[len(calls)-1].Text = call.Error
		}
	}
	return calls
}

// codemodeObject returns the result object a codemode call returned, or "" when
// the result is not the codemode envelope.
func codemodeObject(text string) string {
	var parsed struct {
		Result json.RawMessage `json:"result"`
		Calls  json.RawMessage `json:"calls"`
	}
	if json.Unmarshal([]byte(text), &parsed) != nil || len(parsed.Result) == 0 {
		return ""
	}
	return string(parsed.Result)
}

// childrenOf returns the expanded body of the row's visible calls, one tree
// line each with its result indented under it. A single call draws its summary
// line and result too, so the expanded row always shows the same call line the
// group does.
func childrenOf(in Input, colors *uikit.Colors, calls []Call) []ranch.Element {
	if len(calls) == 0 {
		return nil
	}
	out := make([]ranch.Element, 0, len(calls)*2)
	for i, call := range calls {
		glyph := "├"
		if i == len(calls)-1 {
			glyph = "└"
		}
		head := []ranch.Span{{Text: glyph + " ", Style: ranch.TextStyle{Color: colors.Dim}}}
		head = append(head, callSpansFor(in.registry(), colors, call.Name, call.Args)...)
		row := []ranch.Element{
			ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Shrink: 1},
				Children: []ranch.Element{lineOf(head)},
			},
		}
		if meta := callMetaSpans(in.registry(), call, colors); len(meta) > 0 {
			row = append(row, ranch.Box{
				Style:    ranch.BoxStyle{Flex: ranch.StyleFlexRow, Shrink: 0},
				Children: []ranch.Element{lineOf(meta)},
			})
		}
		out = append(out, ranch.Box{Style: ranch.BoxStyle{Flex: ranch.StyleFlexRow}, Children: row})
		if result := callResult(in, call, colors); len(result) > 0 {
			out = append(out, ranch.Box{
				Style:    resultBoxStyle(colors, i < len(calls)-1),
				Children: result,
			})
		}
	}
	return out
}

// resultBoxStyle indents a call's result under the call name. A call that
// more calls follow draws a dim left bar so its result reads as still open;
// the last call closes the branch, so its result sits plain.
func resultBoxStyle(colors *uikit.Colors, more bool) ranch.BoxStyle {
	style := ranch.BoxStyle{Flex: ranch.StyleFlexCol, Padding: ranch.Padding{Left: treeIndent}}
	if more {
		style.Border = ranch.BorderStyleCustom{Left: true, Vertical: '│'}
		style.Color = colors.BorderSubtle
	}
	return style
}

// treeIndent is the columns a call's result sits in, lining it up under the
// call name after the two-cell tree glyph.
const treeIndent = 2

// callResult draws one call's body, using its renderer when the tool has one
// and the raw result otherwise.
func callResult(in Input, call Call, colors *uikit.Colors) []ranch.Element {
	if renderer, ok := in.registry().Lookup(call.Name); ok && renderer.Result != nil {
		if body := renderer.Result(View(colors), json.RawMessage(call.Args), call.Text); len(body) > 0 {
			return body
		}
	}
	if call.Text == "" {
		return nil
	}
	return []ranch.Element{ranch.Text{Style: ranch.TextStyle{Color: colors.Muted}, Child: call.Text}}
}

// callMetaSpans draws a call's summary in the parent group's header: whatever
// the tool's own RenderMeta draws, then its failure or cancel and duration.
func callMetaSpans(registry *Registry, call Call, colors *uikit.Colors) []ranch.Span {
	var spans []ranch.Span
	if renderer, ok := registry.Lookup(call.Name); ok && renderer.Meta != nil {
		spans = append(spans, renderer.Meta(View(colors), json.RawMessage(call.Args), call.Text)...)
	}
	switch {
	case call.Failed && call.Text != "":
		spans = append(spans, ranch.Span{Text: " · " + strings.Join(strings.Fields(call.Text), " "), Style: ranch.TextStyle{Color: colors.Danger}})
	case call.Canceled:
		spans = append(spans, ranch.Span{Text: " · canceled", Style: ranch.TextStyle{Color: colors.Warning}})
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
		if body := renderer.Result(View(colors), json.RawMessage(in.Args), in.Text); len(body) > 0 {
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
