package find

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tools"
)

// Call draws "Find query".
func Call(view tools.View, args json.RawMessage) []ranch.Span {
	var parsed arguments
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Query == "" {
		return nil
	}
	spans := []ranch.Span{{Text: "Find", Style: ranch.TextStyle{Color: view.Colors.Foreground, Bold: true}},
		{Text: " " + parsed.Query, Style: ranch.TextStyle{Color: view.Colors.Muted}}}
	if parsed.Path != "" {
		spans = append(spans, ranch.Span{Text: " " + parsed.Path, Style: ranch.TextStyle{Color: view.Colors.Dim}})
	}
	return spans
}

const maxResultLines = 4

// Result draws the header plus up to maxResultLines body lines.
func Result(view tools.View, _ json.RawMessage, result string) []ranch.Element {
	if result == "" {
		return nil
	}
	lines := splitLines(result)
	shown := min(len(lines), maxResultLines)
	out := make([]ranch.Element, 0, shown)
	for _, line := range lines[:shown] {
		color := view.Colors.Muted
		if strings.HasPrefix(line, "internal/") || strings.HasPrefix(line, "./") || strings.Contains(line, "/ (") {
			color = view.Colors.Foreground
		}
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: strings.ReplaceAll(line, "\t", "   "), Style: ranch.TextStyle{Color: color}}}}, Wrap: true})
	}
	if len(lines) > maxResultLines {
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: "... " + strconv.Itoa(len(lines)-maxResultLines) + " lines", Style: ranch.TextStyle{Color: view.Colors.Dim}}}}, Wrap: true})
	}
	return out
}

// Meta draws the file count from the header.
func Meta(view tools.View, _ json.RawMessage, result string) []ranch.Span {
	lines := splitLines(result)
	if len(lines) == 0 {
		return nil
	}
	first := lines[0]
	i := strings.Index(first, " files")
	if i < 0 {
		i = strings.Index(first, " file")
	}
	if i < 0 {
		return nil
	}
	label := first[:i]
	if j := strings.IndexByte(label, ' '); j >= 0 {
		label = label[:j]
	}
	return []ranch.Span{{Text: " · " + label + " files", Style: ranch.TextStyle{Color: view.Colors.Dim}}}
}
