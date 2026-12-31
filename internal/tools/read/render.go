package read

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tools"
)

// Call draws "Read path:10-14" with the line range when the call pages.
func Call(view tools.View, args json.RawMessage) []ranch.Span {
	var parsed arguments
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Path == "" {
		return nil
	}
	title := bold(view, "Read")
	if arg := parsed.Path + rangeSuffix(parsed.Offset, parsed.Limit); arg != "" {
		title = append(title, muted(view, " "+arg))
	}
	return title
}

// maxResultLines bounds the lines Result draws.
const maxResultLines = 4

// Result draws up to maxResultLines selected lines with dim line numbers.
// Lines past the limit collapse to one "... N lines" line, like shell output.
func Result(view tools.View, args json.RawMessage, result string) []ranch.Element {
	if result == "" {
		return nil
	}
	var parsed arguments
	_ = json.Unmarshal(args, &parsed)
	start := max(parsed.Offset, 1)
	lines := splitLines(result)
	shown := min(len(lines), maxResultLines)
	width := len(strconv.Itoa(start + shown - 1))
	out := make([]ranch.Element, 0, shown)
	for i, line := range lines[:shown] {
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{
			{Text: fmt.Sprintf("%*d ", width, start+i), Style: ranch.TextStyle{Color: view.Colors.Dim}},
			{Text: expandTabs(line), Style: ranch.TextStyle{Color: view.Colors.Muted}},
		}}, Wrap: true})
	}
	if len(lines) > maxResultLines {
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: "... " + strconv.Itoa(len(lines)-maxResultLines) + " lines", Style: ranch.TextStyle{Color: view.Colors.Dim}}}}, Wrap: true})
	}
	return out
}

// Meta draws the call's returned line count.
func Meta(view tools.View, _ json.RawMessage, result string) []ranch.Span {
	lines := len(splitLines(result))
	if lines == 0 {
		return nil
	}
	label := strconv.Itoa(lines) + " lines"
	if lines == 1 {
		label = "1 line"
	}
	return []ranch.Span{{Text: " · " + label, Style: ranch.TextStyle{Color: view.Colors.Dim}}}
}

// rangeSuffix renders a read call's line range as ":10-14", or "" when the
// call reads the whole file.
func rangeSuffix(offset, limit int) string {
	if offset <= 0 && limit <= 0 {
		return ""
	}
	start := max(offset, 1)
	if limit <= 0 {
		return ":" + strconv.Itoa(start) + "-"
	}
	return ":" + strconv.Itoa(start) + "-" + strconv.Itoa(start+limit-1)
}

func bold(view tools.View, text string) []ranch.Span {
	return []ranch.Span{{Text: text, Style: ranch.TextStyle{Color: view.Colors.Foreground, Bold: true}}}
}

func muted(view tools.View, text string) ranch.Span {
	return ranch.Span{Text: text, Style: ranch.TextStyle{Color: view.Colors.Muted}}
}

// splitLines splits text into lines, dropping trailing empty ones.
func splitLines(text string) []string {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// expandTabs replaces tabs with three spaces so output aligns.
func expandTabs(text string) string {
	return strings.ReplaceAll(text, "\t", "   ")
}
