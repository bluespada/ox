package write

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tools"
)

// Call draws "Write(path)".
func Call(view tools.View, args json.RawMessage) []ranch.Span {
	var parsed arguments
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Path == "" {
		return nil
	}
	return title(view, "Write", parsed.Path)
}

// Result draws the written content as added lines.
func Result(view tools.View, args json.RawMessage, _ string) []ranch.Element {
	var parsed arguments
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Content == "" {
		return nil
	}
	lines := splitLines(parsed.Content)
	out := make([]ranch.Element, 0, len(lines))
	for _, line := range lines {
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: "+" + expandTabs(line), Style: ranch.TextStyle{Color: view.Colors.Success}}}}, Wrap: true})
	}
	return out
}

// Meta draws the lines the write adds.
func Meta(view tools.View, args json.RawMessage, _ string) []ranch.Span {
	var parsed arguments
	if err := json.Unmarshal(args, &parsed); err != nil {
		return nil
	}
	if lines := len(splitLines(parsed.Content)); lines > 0 {
		return []ranch.Span{{Text: " · +" + strconv.Itoa(lines), Style: ranch.TextStyle{Color: view.Colors.Success}}}
	}
	return nil
}

func title(view tools.View, name, arg string) []ranch.Span {
	spans := []ranch.Span{{Text: name, Style: ranch.TextStyle{Color: view.Colors.Foreground, Bold: true}}}
	if arg != "" {
		spans = append(spans, ranch.Span{Text: " " + arg, Style: ranch.TextStyle{Color: view.Colors.Muted}})
	}
	return spans
}

func splitLines(text string) []string {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func expandTabs(text string) string {
	return strings.ReplaceAll(text, "\t", "   ")
}
