package tool

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tools"
	"github.com/bluespada/ox/internal/tools/edit"
	"github.com/bluespada/ox/internal/tools/find"
	"github.com/bluespada/ox/internal/tools/grep"
	"github.com/bluespada/ox/internal/tools/read"
	"github.com/bluespada/ox/internal/tools/shell"
	"github.com/bluespada/ox/internal/tools/skills"
	"github.com/bluespada/ox/internal/tools/write"
)

// registerBuiltin installs the renderers the built-in tool definitions carry.
// A tool outside this list, such as an MCP or extension tool, renders its own
// row through its FunctionDefinition, so nothing here names it.
func registerBuiltin(registry *Registry) {
	for _, definition := range builtinDefinitions() {
		registry.Register(definition)
	}
	registry.RegisterRenderer("tools_search", Renderer{
		Call:   renderToolsSearchCall,
		Result: renderToolsSearchResult,
		Meta:   renderToolsSearchMeta,
	})
	registry.RegisterRenderer(CodemodeName, Renderer{
		Call: func(view tools.View, args json.RawMessage) []ranch.Span {
			return renderCodemode(view, registry, args)
		},
		Result: renderCodemodeResult,
	})
}

// builtinDefinitions returns the definitions of every built-in tool, each
// carrying the renderers its own package ships.
func builtinDefinitions() []tools.FunctionDefinition {
	functions := []tools.Function{}
	functions = append(functions, read.New("")...)
	functions = append(functions, write.New("")...)
	functions = append(functions, edit.New("")...)
	functions = append(functions, shell.New("", "")...)
	functions = append(functions, find.New("")...)
	functions = append(functions, grep.New("")...)
	functions = append(functions, skills.New(nil)...)
	definitions := make([]tools.FunctionDefinition, 0, len(functions))
	for _, function := range functions {
		definitions = append(definitions, function.Definition())
	}
	return definitions
}

// maxToolsSearchLines bounds the match lines a tools_search result draws.
const maxToolsSearchLines = 4

type toolsSearchHit struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Call        string `json:"call"`
	Example     string `json:"example,omitempty"`
}

type toolsSearchArguments struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

// renderToolsSearchCall draws "ToolsSearch(query)".
func renderToolsSearchCall(view tools.View, args json.RawMessage) []ranch.Span {
	var parsed toolsSearchArguments
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Query == "" {
		return nil
	}
	return []ranch.Span{
		{Text: "ToolsSearch", Style: ranch.TextStyle{Color: view.Colors.Foreground, Bold: true}},
		{Text: " " + oneLine(parsed.Query), Style: ranch.TextStyle{Color: view.Colors.Muted}},
	}
}

// renderToolsSearchResult draws up to maxToolsSearchLines hits as a bold
// name and muted call signature. Hits past the limit collapse to one
// "... N tools" line.
func renderToolsSearchResult(view tools.View, _ json.RawMessage, text string) []ranch.Element {
	var hits []toolsSearchHit
	if err := json.Unmarshal([]byte(text), &hits); err != nil || len(hits) == 0 {
		return nil
	}
	shown := hits[:min(len(hits), maxToolsSearchLines)]
	out := make([]ranch.Element, 0, len(shown)+1)
	for _, hit := range shown {
		spans := []ranch.Span{{Text: hit.Name, Style: ranch.TextStyle{Color: view.Colors.Foreground, Bold: true}}}
		if hit.Call != "" {
			spans = append(spans, ranch.Span{Text: " " + oneLine(hit.Call), Style: ranch.TextStyle{Color: view.Colors.Muted}})
		}
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{spans}, Wrap: true})
	}
	if len(hits) > maxToolsSearchLines {
		label := strconv.Itoa(len(hits)-maxToolsSearchLines) + " tools"
		if len(hits)-maxToolsSearchLines == 1 {
			label = "1 tool"
		}
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: "... " + label, Style: ranch.TextStyle{Color: view.Colors.Dim}}}}, Wrap: true})
	}
	return out
}

// renderToolsSearchMeta draws the hit count of a tools_search result.
func renderToolsSearchMeta(view tools.View, _ json.RawMessage, text string) []ranch.Span {
	var hits []toolsSearchHit
	if err := json.Unmarshal([]byte(text), &hits); err != nil || len(hits) == 0 {
		return nil
	}
	label := strconv.Itoa(len(hits)) + " tools"
	if len(hits) == 1 {
		label = "1 tool"
	}
	return []ranch.Span{{Text: " · " + label, Style: ranch.TextStyle{Color: view.Colors.Dim}}}
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// renderCodemode draws the functions a codemode script invokes, each in bold
// separated by ", ".
func renderCodemode(view tools.View, registry *Registry, args json.RawMessage) []ranch.Span {
	calls := codemodeCalls(codemodeCode(string(args)), registry)
	if len(calls) == 0 {
		return nil
	}
	spans := make([]ranch.Span, 0, len(calls)*2)
	for i, call := range calls {
		if i > 0 {
			spans = append(spans, ranch.Span{Text: ", ", Style: ranch.TextStyle{Color: view.Colors.Muted}})
		}
		spans = append(spans, ranch.Span{Text: DisplayCall(call), Style: ranch.TextStyle{Color: view.Colors.Foreground, Bold: true}})
	}
	return spans
}

// codemodeResultLines bounds the lines a codemode result body shows.
const codemodeResultLines = 3

// renderCodemodeResult draws the script's returned object, one muted line per
// field, cut to a few lines so a long result does not fill the transcript.
func renderCodemodeResult(view tools.View, _ json.RawMessage, result string) []ranch.Element {
	body := codemodeObject(result)
	if body == "" {
		body = result
	}
	lines := textLines(prettyJSON(body))
	if len(lines) > codemodeResultLines {
		lines = append(lines[:codemodeResultLines], "…")
	}
	out := make([]ranch.Element, 0, len(lines))
	for _, line := range lines {
		out = append(out, spanLine(ranch.Span{Text: expandTabs(line), Style: ranch.TextStyle{Color: view.Colors.Muted}}))
	}
	return out
}

// prettyJSON indents a JSON object for the row body, falling back to the raw
// text when it does not decode.
func prettyJSON(text string) string {
	var value any
	if json.Unmarshal([]byte(text), &value) != nil {
		return text
	}
	indented, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return text
	}
	return string(indented)
}

// spanLine wraps one span as a wrapped element.
func spanLine(span ranch.Span) ranch.Element {
	return ranch.Spans{Lines: [][]ranch.Span{{span}}, Wrap: true}
}

// textLines splits result text into lines, dropping trailing empty ones.
func textLines(text string) []string {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// expandTabs replaces tabs with three spaces so output aligns.
func expandTabs(text string) string {
	return strings.ReplaceAll(text, "	", "   ")
}
