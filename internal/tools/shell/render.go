package shell

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/bluespada/ranch"

	"github.com/bluespada/ox/internal/tools"
)

// RenderCall draws "Shell(command)" with the command flattened to one line.
func RenderCall(view tools.View, args json.RawMessage) []ranch.Span {
	var parsed shellArguments
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Command == "" {
		return nil
	}
	return title(view, "Shell", oneLine(parsed.Command))
}

// RenderOutputCall draws "ShellOutput(id)".
func RenderOutputCall(view tools.View, args json.RawMessage) []ranch.Span {
	return idCall(view, args, "ShellOutput")
}

// RenderKillCall draws "ShellKill(id)".
func RenderKillCall(view tools.View, args json.RawMessage) []ranch.Span {
	return idCall(view, args, "ShellKill")
}

func idCall(view tools.View, args json.RawMessage, name string) []ranch.Span {
	var parsed idArguments
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.ID == "" {
		return nil
	}
	return title(view, name, parsed.ID)
}

// maxResultLines bounds the output lines RenderResult draws.
const maxResultLines = 4

// RenderResult draws up to maxResultLines lines of stdout and stderr, then
// the exit state of a shell run. Output past the limit collapses to one
// "... N lines" line.
func RenderResult(view tools.View, _ json.RawMessage, text string) []ranch.Element {
	var parsed Result
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil
	}
	stdout := splitLines(parsed.Stdout)
	stderr := splitLines(parsed.Stderr)
	total := len(stdout) + len(stderr)
	shown := min(total, maxResultLines)
	var out []ranch.Element
	for _, line := range stdout[:min(shown, len(stdout))] {
		out = append(out, lineElement(view.Colors.Muted, expandTabs(line)))
	}
	if shown > len(stdout) {
		for _, line := range stderr[:shown-len(stdout)] {
			out = append(out, lineElement(view.Colors.Danger, expandTabs(line)))
		}
	}
	if total > maxResultLines {
		out = append(out, lineElement(view.Colors.Dim, "... "+strconv.Itoa(total-maxResultLines)+" lines"))
	}
	switch {
	case parsed.Running:
		out = append(out, lineElement(view.Colors.Dim, "running"))
	case parsed.TimedOut:
		out = append(out, lineElement(view.Colors.Warning, "timed out"))
	case parsed.ExitCode != nil && *parsed.ExitCode != 0:
		out = append(out, lineElement(view.Colors.Danger, "exit "+strconv.Itoa(*parsed.ExitCode)))
	}
	return out
}

// RenderMeta draws a shell call's output line count and timeout.
func RenderMeta(view tools.View, args json.RawMessage, text string) []ranch.Span {
	var spans []ranch.Span
	if lines := outputLines(text); lines > 0 {
		label := strconv.Itoa(lines) + " lines"
		if lines == 1 {
			label = "1 line"
		}
		spans = append(spans, ranch.Span{Text: " · " + label, Style: ranch.TextStyle{Color: view.Colors.Dim}})
	}
	var parsed shellArguments
	if json.Unmarshal(args, &parsed) == nil && parsed.Timeout > 0 {
		spans = append(spans, ranch.Span{Text: " · timeout=" + strconv.Itoa(parsed.Timeout) + "s", Style: ranch.TextStyle{Color: view.Colors.Dim}})
	}
	return spans
}

// outputLines counts the stdout and stderr lines of a shell result.
func outputLines(text string) int {
	var parsed Result
	if json.Unmarshal([]byte(text), &parsed) != nil {
		return 0
	}
	return len(splitLines(parsed.Stdout)) + len(splitLines(parsed.Stderr))
}

func title(view tools.View, name, arg string) []ranch.Span {
	spans := []ranch.Span{{Text: name, Style: ranch.TextStyle{Color: view.Colors.Foreground, Bold: true}}}
	if arg != "" {
		spans = append(spans, ranch.Span{Text: " " + arg, Style: ranch.TextStyle{Color: view.Colors.Muted}})
	}
	return spans
}

func lineElement(color ranch.Color, text string) ranch.Element {
	return ranch.Spans{Lines: [][]ranch.Span{{{Text: text, Style: ranch.TextStyle{Color: color}}}}, Wrap: true}
}

// splitLines splits text into lines, dropping trailing empty ones.
func splitLines(text string) []string {
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func expandTabs(text string) string {
	return strings.ReplaceAll(text, "\t", "   ")
}
