package edit

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tools"
)

// Call draws "Edit(path)".
func Call(view tools.View, args json.RawMessage) []ranch.Span {
	var parsed replaceArguments
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Path == "" {
		return nil
	}
	return title(view, "Edit", parsed.Path)
}

// Result draws the replaced text as removed and added lines.
func Result(view tools.View, args json.RawMessage, _ string) []ranch.Element {
	var parsed replaceArguments
	if err := json.Unmarshal(args, &parsed); err != nil {
		return nil
	}
	out := make([]ranch.Element, 0)
	for _, line := range splitLines(parsed.OldText) {
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: "-" + expandTabs(line), Style: ranch.TextStyle{Color: view.Colors.Danger}}}}, Wrap: true})
	}
	for _, line := range splitLines(parsed.NewText) {
		out = append(out, ranch.Spans{Lines: [][]ranch.Span{{{Text: "+" + expandTabs(line), Style: ranch.TextStyle{Color: view.Colors.Success}}}}, Wrap: true})
	}
	return out
}

// Meta draws the lines the edit replaces and adds.
func Meta(view tools.View, args json.RawMessage, _ string) []ranch.Span {
	var parsed replaceArguments
	if err := json.Unmarshal(args, &parsed); err != nil {
		return nil
	}
	return diffSpans(view, len(splitLines(parsed.NewText)), len(splitLines(parsed.OldText)))
}

// PatchCall draws "EditPatch(path)".
func PatchCall(view tools.View, args json.RawMessage) []ranch.Span {
	var parsed patchArguments
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Path == "" {
		return nil
	}
	return title(view, "EditPatch", parsed.Path)
}

// PatchResult draws the unified diff the patch applies.
func PatchResult(view tools.View, args json.RawMessage, _ string) []ranch.Element {
	var parsed patchArguments
	if err := json.Unmarshal(args, &parsed); err != nil || parsed.Patch == "" {
		return nil
	}
	return []ranch.Element{components.Diff{
		Content: parsed.Patch,
		Style: components.DiffStyle{
			Added:      view.Colors.Success,
			Removed:    view.Colors.Danger,
			Context:    view.Colors.Muted,
			HunkHeader: view.Colors.Dim,
		},
	}}
}

// PatchMeta draws the lines the patch adds and removes, ignoring the file
// headers.
func PatchMeta(view tools.View, args json.RawMessage, _ string) []ranch.Span {
	var parsed patchArguments
	if err := json.Unmarshal(args, &parsed); err != nil {
		return nil
	}
	added, removed := 0, 0
	for _, line := range splitLines(parsed.Patch) {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
	}
	return diffSpans(view, added, removed)
}

// diffSpans draws the added and removed line counts in the diff colors.
func diffSpans(view tools.View, added, removed int) []ranch.Span {
	var spans []ranch.Span
	if added > 0 {
		spans = append(spans, ranch.Span{Text: " · +" + strconv.Itoa(added), Style: ranch.TextStyle{Color: view.Colors.Success}})
	}
	if removed > 0 {
		spans = append(spans, ranch.Span{Text: " -" + strconv.Itoa(removed), Style: ranch.TextStyle{Color: view.Colors.Danger}})
	}
	return spans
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
