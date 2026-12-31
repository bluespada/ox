package grep

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tools"
)

// Call draws "Grep pattern".
func Call(view tools.View, args json.RawMessage) []ranch.Span {
	var parsed arguments
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Pattern == "" {
		return nil
	}
	spans := []ranch.Span{{Text: "Grep", Style: ranch.TextStyle{Color: view.Colors.Foreground, Bold: true}},
		{Text: " " + parsed.Pattern, Style: ranch.TextStyle{Color: view.Colors.Muted}}}
	if parsed.Path != "" {
		spans = append(spans, ranch.Span{Text: " " + parsed.Path, Style: ranch.TextStyle{Color: view.Colors.Dim}})
	}
	return spans
}

const maxResultLines = 4

// Result draws the header plus up to maxResultLines body lines. The full
// grouped result still goes to the model; only the TUI row is capped,
// like read and shell.
func Result(view tools.View, _ json.RawMessage, result string) []ranch.Element {
	if result == "" {
		return nil
	}
	lines := splitLines(result)
	shown := min(len(lines), maxResultLines)
	out := make([]ranch.Element, 0, shown)
	for i, line := range lines[:shown] {
		color := view.Colors.Muted
		if i > 0 && !strings.HasPrefix(line, "  ") {
			color = view.Colors.Foreground
		}
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: strings.ReplaceAll(line, "\t", "   "), Style: ranch.TextStyle{Color: color}}}}, Wrap: true})
	}
	if len(lines) > maxResultLines {
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: "... " + strconv.Itoa(len(lines)-maxResultLines) + " lines", Style: ranch.TextStyle{Color: view.Colors.Dim}}}}, Wrap: true})
	}
	return out
}

// Meta draws the header totals.
func Meta(view tools.View, _ json.RawMessage, result string) []ranch.Span {
	lines := splitLines(result)
	if len(lines) == 0 {
		return nil
	}
	return []ranch.Span{{Text: " \u00b7 " + lines[0], Style: ranch.TextStyle{Color: view.Colors.Dim}}}
}
