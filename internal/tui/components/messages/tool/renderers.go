package tool

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tools/edit"
	"github.com/bluespada/ox/internal/tools/read"
	"github.com/bluespada/ox/internal/tools/shell"
	"github.com/bluespada/ox/internal/tools/skills"
	"github.com/bluespada/ox/internal/tools/write"
)

// registerBuiltin installs the renderer for every built-in tool.
func registerBuiltin(registry *Registry) {
	registry.Register(CodemodeName, Renderer{Call: renderCodemode, Result: renderCodemodeResult})
	registry.Register(read.Name, Renderer{Call: renderRead, Result: renderReadResult})
	registry.Register(write.Name, Renderer{Call: renderWrite, Result: renderWriteResult})
	registry.Register(edit.Name, Renderer{Call: renderEdit, Result: renderEditResult})
	registry.Register(edit.PatchName, Renderer{Call: renderEditPatch, Result: renderEditPatchResult})
	registry.Register(shell.Name, Renderer{Call: renderShell, Result: renderShellResult})
	registry.Register(shell.OutputName, Renderer{Call: renderShellOutput, Result: renderShellResult})
	registry.Register(shell.KillName, Renderer{Call: renderShellKill, Result: renderShellResult})
	registry.Register(skills.SearchName, Renderer{Call: renderSkillsSearch, Result: renderSkillsSearchResult})
	registry.Register(skills.ReadName, Renderer{Call: renderSkillsRead, Result: renderSkillsReadResult})
}

// renderCodemode draws the functions a codemode script invokes, each in bold
// separated by ", ".
func renderCodemode(rc RenderContext, args json.RawMessage) []ranch.Span {
	calls := codemodeCalls(codemodeCode(string(args)), rc.Registry)
	if len(calls) == 0 {
		return nil
	}
	spans := make([]ranch.Span, 0, len(calls)*2)
	for i, call := range calls {
		if i > 0 {
			spans = append(spans, ranch.Span{Text: ", ", Style: ranch.TextStyle{Color: rc.Colors.Muted}})
		}
		spans = append(spans, ranch.Span{Text: DisplayCall(call), Style: ranch.TextStyle{Color: rc.Colors.Foreground, Bold: true}})
	}
	return spans
}

// renderCodemodeResult draws the script source in dim lines and its output in
// muted lines.
func renderCodemodeResult(rc RenderContext, args json.RawMessage, result string) []ranch.Element {
	var out []ranch.Element
	for _, line := range textLines(codemodeCode(string(args))) {
		out = append(out, spanLine(ranch.Span{Text: expandTabs(line), Style: ranch.TextStyle{Color: rc.Colors.Dim}}))
	}
	for _, line := range textLines(result) {
		out = append(out, spanLine(ranch.Span{Text: expandTabs(line), Style: ranch.TextStyle{Color: rc.Colors.Muted}}))
	}
	return out
}

// renderRead draws "Read path:10-14" with the line range when the call pages.
func renderRead(rc RenderContext, args json.RawMessage) []ranch.Span {
	var parsed struct {
		Path   string `json:"path"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Path == "" {
		return nil
	}
	return callSpans(rc, "Read", parsed.Path+rangeSuffix(parsed.Offset, parsed.Limit))
}

// renderReadResult draws the selected lines with dim line numbers.
func renderReadResult(rc RenderContext, args json.RawMessage, result string) []ranch.Element {
	if result == "" {
		return nil
	}
	var parsed struct {
		Offset int `json:"offset"`
	}
	_ = json.Unmarshal(args, &parsed)
	start := max(parsed.Offset, 1)
	lines := textLines(result)
	width := len(strconv.Itoa(start + len(lines) - 1))
	out := make([]ranch.Element, 0, len(lines))
	for i, line := range lines {
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{
			{Text: fmt.Sprintf("%*d ", width, start+i), Style: ranch.TextStyle{Color: rc.Colors.Dim}},
			{Text: expandTabs(line), Style: ranch.TextStyle{Color: rc.Colors.Muted}},
		}}, Wrap: true})
	}
	return out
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

// renderWrite draws "Write(path)".
func renderWrite(rc RenderContext, args json.RawMessage) []ranch.Span {
	var parsed struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Path == "" {
		return nil
	}
	return callSpans(rc, "Write", parsed.Path)
}

// renderWriteResult draws the written content as added lines.
func renderWriteResult(rc RenderContext, args json.RawMessage, _ string) []ranch.Element {
	var parsed struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Content == "" {
		return nil
	}
	return addedLines(rc, textLines(parsed.Content))
}

// renderEdit draws "Edit(path)".
func renderEdit(rc RenderContext, args json.RawMessage) []ranch.Span {
	var parsed struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Path == "" {
		return nil
	}
	return callSpans(rc, "Edit", parsed.Path)
}

// renderEditResult draws the replaced text as removed and added lines.
func renderEditResult(rc RenderContext, args json.RawMessage, _ string) []ranch.Element {
	var parsed struct {
		OldText string `json:"oldText"`
		NewText string `json:"newText"`
	}
	if err := json.Unmarshal(args, &parsed); err != nil {
		return nil
	}
	return diffLines(rc, removedLines(rc, textLines(parsed.OldText)), addedLines(rc, textLines(parsed.NewText)))
}

// renderEditPatch draws "EditPatch(path)".
func renderEditPatch(rc RenderContext, args json.RawMessage) []ranch.Span {
	var parsed struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Path == "" {
		return nil
	}
	return callSpans(rc, "EditPatch", parsed.Path)
}

// renderEditPatchResult draws the unified diff the patch applies.
func renderEditPatchResult(rc RenderContext, args json.RawMessage, _ string) []ranch.Element {
	var parsed struct {
		Patch string `json:"patch"`
	}
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Patch == "" {
		return nil
	}
	return []ranch.Element{components.Diff{
		Content: parsed.Patch,
		Style: components.DiffStyle{
			Added:      rc.Colors.Success,
			Removed:    rc.Colors.Danger,
			Context:    rc.Colors.Muted,
			HunkHeader: rc.Colors.Dim,
		},
	}}
}

// renderShell draws "Shell(command)" with the command flattened to one line.
func renderShell(rc RenderContext, args json.RawMessage) []ranch.Span {
	var parsed struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Command == "" {
		return nil
	}
	return callSpans(rc, "Shell", oneLine(parsed.Command))
}

// renderShellOutput draws "ShellOutput(id)".
func renderShellOutput(rc RenderContext, args json.RawMessage) []ranch.Span {
	return shellIDSpans(rc, args, "ShellOutput")
}

// renderShellKill draws "ShellKill(id)".
func renderShellKill(rc RenderContext, args json.RawMessage) []ranch.Span {
	return shellIDSpans(rc, args, "ShellKill")
}

func shellIDSpans(rc RenderContext, args json.RawMessage, title string) []ranch.Span {
	var parsed struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.ID == "" {
		return nil
	}
	return callSpans(rc, title, parsed.ID)
}

// renderShellResult draws stdout, stderr, and the exit state of a shell run.
func renderShellResult(rc RenderContext, _ json.RawMessage, result string) []ranch.Element {
	var parsed struct {
		Stdout   string `json:"stdout"`
		Stderr   string `json:"stderr"`
		ExitCode *int   `json:"exitCode"`
		Running  bool   `json:"running"`
		TimedOut bool   `json:"timedOut"`
	}
	if err := json.Unmarshal([]byte(result), &parsed); err != nil {
		return nil
	}
	var out []ranch.Element
	for _, line := range textLines(parsed.Stdout) {
		out = append(out, spanLine(ranch.Span{Text: expandTabs(line), Style: ranch.TextStyle{Color: rc.Colors.Muted}}))
	}
	for _, line := range textLines(parsed.Stderr) {
		out = append(out, spanLine(ranch.Span{Text: expandTabs(line), Style: ranch.TextStyle{Color: rc.Colors.Danger}}))
	}
	switch {
	case parsed.Running:
		out = append(out, spanLine(ranch.Span{Text: "running", Style: ranch.TextStyle{Color: rc.Colors.Dim}}))
	case parsed.TimedOut:
		out = append(out, spanLine(ranch.Span{Text: "timed out", Style: ranch.TextStyle{Color: rc.Colors.Warning}}))
	case parsed.ExitCode != nil && *parsed.ExitCode != 0:
		out = append(out, spanLine(ranch.Span{Text: "exit " + strconv.Itoa(*parsed.ExitCode), Style: ranch.TextStyle{Color: rc.Colors.Danger}}))
	}
	return out
}

// renderSkillsSearch draws "SkillsSearch(query)".
func renderSkillsSearch(rc RenderContext, args json.RawMessage) []ranch.Span {
	var parsed struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Query == "" {
		return nil
	}
	return callSpans(rc, "SkillsSearch", oneLine(parsed.Query))
}

// renderSkillsSearchResult draws each match as a bold name and muted
// description.
func renderSkillsSearchResult(rc RenderContext, _ json.RawMessage, result string) []ranch.Element {
	var matches []skills.SearchResult
	if err := json.Unmarshal([]byte(result), &matches); err != nil || len(matches) == 0 {
		return nil
	}
	out := make([]ranch.Element, 0, len(matches))
	for _, match := range matches {
		spans := []ranch.Span{{Text: match.Name, Style: ranch.TextStyle{Color: rc.Colors.Foreground, Bold: true}}}
		if match.Description != "" {
			spans = append(spans, ranch.Span{Text: " " + match.Description, Style: ranch.TextStyle{Color: rc.Colors.Muted}})
		}
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{spans}, Wrap: true})
	}
	return out
}

// renderSkillsRead draws "SkillsRead(name)".
func renderSkillsRead(rc RenderContext, args json.RawMessage) []ranch.Span {
	var parsed struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Name == "" {
		return nil
	}
	return callSpans(rc, "SkillsRead", parsed.Name)
}

// renderSkillsReadResult draws the skill's markdown body as muted lines.
func renderSkillsReadResult(rc RenderContext, _ json.RawMessage, result string) []ranch.Element {
	if result == "" {
		return nil
	}
	lines := textLines(result)
	out := make([]ranch.Element, 0, len(lines))
	for _, line := range lines {
		out = append(out, spanLine(ranch.Span{Text: expandTabs(line), Style: ranch.TextStyle{Color: rc.Colors.Muted}}))
	}
	return out
}

// callDiff reports the lines a call adds and removes, ok false for a call that
// changes no file.
func callDiff(name, args string) (added, removed int, ok bool) {
	switch name {
	case write.Name:
		var parsed struct {
			Content string `json:"content"`
		}
		if json.Unmarshal([]byte(args), &parsed) != nil {
			return 0, 0, false
		}
		return len(textLines(parsed.Content)), 0, true
	case edit.Name:
		var parsed struct {
			OldText string `json:"oldText"`
			NewText string `json:"newText"`
		}
		if json.Unmarshal([]byte(args), &parsed) != nil {
			return 0, 0, false
		}
		return len(textLines(parsed.NewText)), len(textLines(parsed.OldText)), true
	case edit.PatchName:
		var parsed struct {
			Patch string `json:"patch"`
		}
		if json.Unmarshal([]byte(args), &parsed) != nil {
			return 0, 0, false
		}
		for _, line := range textLines(parsed.Patch) {
			switch {
			case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
			case strings.HasPrefix(line, "+"):
				added++
			case strings.HasPrefix(line, "-"):
				removed++
			}
		}
		return added, removed, true
	}
	return 0, 0, false
}

// callSpans draws a tool title in bold with its argument muted after a space.
func callSpans(rc RenderContext, title, arg string) []ranch.Span {
	spans := []ranch.Span{{Text: title, Style: ranch.TextStyle{Color: rc.Colors.Foreground, Bold: true}}}
	if arg != "" {
		spans = append(spans, ranch.Span{Text: " " + arg, Style: ranch.TextStyle{Color: rc.Colors.Muted}})
	}
	return spans
}

// addedLines marks lines as added in the success color.
func addedLines(rc RenderContext, lines []string) []ranch.Element {
	out := make([]ranch.Element, 0, len(lines))
	for _, line := range lines {
		out = append(out, spanLine(ranch.Span{Text: "+" + expandTabs(line), Style: ranch.TextStyle{Color: rc.Colors.Success}}))
	}
	return out
}

// removedLines marks lines as removed in the danger color.
func removedLines(rc RenderContext, lines []string) []ranch.Element {
	out := make([]ranch.Element, 0, len(lines))
	for _, line := range lines {
		out = append(out, spanLine(ranch.Span{Text: "-" + expandTabs(line), Style: ranch.TextStyle{Color: rc.Colors.Danger}}))
	}
	return out
}

// diffLines concatenates removed lines before added lines.
func diffLines(_ RenderContext, removed, added []ranch.Element) []ranch.Element {
	return append(removed, added...)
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

// oneLine collapses newlines and runs of spaces so a command fits the header.
func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// expandTabs replaces tabs with three spaces so output aligns.
func expandTabs(text string) string {
	return strings.ReplaceAll(text, "\t", "   ")
}
