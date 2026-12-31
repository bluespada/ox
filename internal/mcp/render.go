package mcp

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tools"
)

// RenderCall draws the MCP tool name for one call row.
func RenderCall(view tools.View, _ json.RawMessage) []ranch.Span {
	return []ranch.Span{{Text: "MCP", Style: ranch.TextStyle{Color: view.Colors.Foreground, Bold: true}}}
}

// maxResultLines bounds the lines RenderResult draws.
const maxResultLines = 4

// RenderResult draws up to maxResultLines of result text; overflow collapses
// to one dim "... N lines" line, matching the built-in tools.
func RenderResult(view tools.View, _ json.RawMessage, text string) []ranch.Element {
	if text == "" {
		return nil
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	shown := min(len(lines), maxResultLines)
	out := make([]ranch.Element, 0, shown+1)
	for _, line := range lines[:shown] {
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: line, Style: ranch.TextStyle{Color: view.Colors.Muted}}}}, Wrap: true})
	}
	if len(lines) > maxResultLines {
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: "... " + strconv.Itoa(len(lines)-maxResultLines) + " lines", Style: ranch.TextStyle{Color: view.Colors.Dim}}}}, Wrap: true})
	}
	return out
}

// RenderMeta draws the result line count.
func RenderMeta(view tools.View, _ json.RawMessage, text string) []ranch.Span {
	if text == "" {
		return nil
	}
	lines := len(strings.Split(strings.TrimRight(text, "\n"), "\n"))
	label := strconv.Itoa(lines) + " lines"
	if lines == 1 {
		label = "1 line"
	}
	return []ranch.Span{{Text: " \u00b7 " + label, Style: ranch.TextStyle{Color: view.Colors.Dim}}}
}
