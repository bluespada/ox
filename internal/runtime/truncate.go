package runtime

import (
	"fmt"
	"os"
	"reflect"
	"unicode/utf8"

	"github.com/bluespada/ox/internal/protocol"
	"github.com/bluespada/ox/internal/util/resolve"
)

// DefaultMaxOutputChars bounds the text of one tool result sent to the
// provider. The limit counts characters (runes), not lines, so a single huge
// line cannot blow up the transcript.
const DefaultMaxOutputChars = 50_000

// Truncation is the result of limiting text to a character budget.
type Truncation struct {
	// Content is the kept text, with a notice when text was omitted.
	Content string
	// Truncated reports whether any characters were omitted.
	Truncated bool
	// TotalChars is the character count before truncation.
	TotalChars int
	// OutputChars is the number of original characters kept.
	OutputChars int
	// MaxChars is the applied character budget.
	MaxChars int
}

// TruncateHead keeps the first maxChars characters of text. It suits outputs
// where the beginning matters, such as file reads.
func TruncateHead(text string, maxChars int) Truncation {
	return truncateText(text, maxChars, true, "")
}

// TruncateTail keeps the last maxChars characters of text. It suits command
// output where the final errors and results matter.
func TruncateTail(text string, maxChars int) Truncation {
	return truncateText(text, maxChars, false, "")
}

// truncateText cuts text to maxChars runes and appends a notice. When more is
// non-empty the notice points at that path for the full text.
func truncateText(text string, maxChars int, head bool, more string) Truncation {
	total := utf8.RuneCountInString(text)
	if maxChars <= 0 || total <= maxChars {
		return Truncation{Content: text, TotalChars: total, OutputChars: total, MaxChars: maxChars}
	}
	runes := []rune(text)
	notice := truncationNotice(maxChars, total, head, more)
	var content string
	if head {
		content = string(runes[:maxChars]) + notice
	} else {
		content = notice + string(runes[total-maxChars:])
	}
	return Truncation{
		Content:     content,
		Truncated:   true,
		TotalChars:  total,
		OutputChars: maxChars,
		MaxChars:    maxChars,
	}
}

// OutputBudget bounds the total characters returned by tool calls during one
// codemode invocation. The threshold is split evenly across the estimated
// number of tool calls using floor division (maxChars / calls), and every call
// is clamped to what remains, so the retained total never exceeds the limit
// and the same script always gets the same split.
type OutputBudget struct {
	remaining int
	quota     int
}

// NewOutputBudget returns a budget for one codemode call split across calls
// tool calls with floor division. A non-positive maxChars disables the limit.
func NewOutputBudget(maxChars, calls int) *OutputBudget {
	if maxChars <= 0 {
		return &OutputBudget{remaining: -1}
	}
	if calls < 1 {
		calls = 1
	}
	quota := maxChars / calls
	if quota < 1 {
		quota = 1
	}
	return &OutputBudget{remaining: maxChars, quota: quota}
}

// Limit limits one tool result against the per-call share and charges the
// characters kept. Calls made after the budget is spent receive empty strings.
func (b *OutputBudget) Limit(result any) any {
	if b == nil || b.remaining < 0 {
		return result
	}
	if b.remaining == 0 {
		return emptyToolOutput(result)
	}
	quota := b.quota
	if quota > b.remaining {
		quota = b.remaining
	}
	limited, kept := limitToolOutput(result, quota)
	b.remaining -= kept
	return limited
}

func emptyToolOutput(result any) any {
	if result == nil {
		return nil
	}
	if _, ok := result.(string); ok {
		return ""
	}
	value, changed, _ := limitValue(reflect.ValueOf(result), 0)
	if !changed {
		return result
	}
	return value.Interface()
}

func truncationNotice(kept, total int, head bool, more string) string {
	omitted := total - kept
	read := ""
	if more != "" {
		read = fmt.Sprintf(", read %s for the full output", more)
	}
	if head {
		return fmt.Sprintf("\n\n[Output truncated: showing first %d of %d chars, %d omitted%s]", kept, total, omitted, read)
	}
	return fmt.Sprintf("[Output truncated: showing last %d of %d chars, %d omitted%s]\n\n", kept, total, omitted, read)
}

// LimitToolMessages copies messages with each tool result text capped at
// maxChars. When a result is cut, the full text is written under the runtime
// dir at tools-call-id/<call id>/<tool name>.log and the truncation notice
// points there so the agent can read more. The input slice and its messages
// are never modified, so the transcript keeps the full result for the next
// turn.
func LimitToolMessages(messages []protocol.Message, maxChars int) []protocol.Message {
	out := make([]protocol.Message, len(messages))
	copy(out, messages)
	for i := range out {
		if out[i].Role != protocol.RoleTool || out[i].Text == "" {
			continue
		}
		if maxChars <= 0 || utf8.RuneCountInString(out[i].Text) <= maxChars {
			continue
		}
		more := spillToolOutput(out[i].ToolCallID, out[i].ToolName, out[i].Text)
		out[i].Text = truncateText(out[i].Text, maxChars, true, more).Content
	}
	return out
}

// spillToolOutput writes the full tool result to the runtime tool log and
// returns its path, or "" when the log cannot be written so the truncation
// notice stays pathless instead of failing the turn.
func spillToolOutput(callID, toolName, text string) string {
	path, err := resolve.ToolLogFile(callID, toolName)
	if err != nil {
		return ""
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return ""
	}
	return path
}

// LimitToolOutput limits every string in a tool result to maxChars characters.
// A top-level string keeps its head; strings inside structs, maps, slices, and
// pointers keep their tail, matching command output where the end matters.
func LimitToolOutput(result any, maxChars int) any {
	limited, _ := limitToolOutput(result, maxChars)
	return limited
}

func limitToolOutput(result any, maxChars int) (limited any, kept int) {
	if result == nil || maxChars <= 0 {
		return result, 0
	}
	if text, ok := result.(string); ok {
		truncated := TruncateHead(text, maxChars)
		return truncated.Content, truncated.OutputChars
	}
	value, changed, kept := limitValue(reflect.ValueOf(result), maxChars)
	if !changed {
		return result, kept
	}
	return value.Interface(), kept
}

func limitValue(value reflect.Value, maxChars int) (limited reflect.Value, changed bool, kept int) {
	if !value.IsValid() {
		return value, false, 0
	}
	switch value.Kind() {
	case reflect.String:
		text := value.String()
		if maxChars <= 0 {
			out := reflect.New(value.Type()).Elem()
			out.SetString("")
			return out, true, 0
		}
		truncated := TruncateTail(text, maxChars)
		if !truncated.Truncated {
			return value, false, utf8.RuneCountInString(text)
		}
		out := reflect.New(value.Type()).Elem()
		out.SetString(truncated.Content)
		return out, true, truncated.OutputChars
	case reflect.Pointer:
		if value.IsNil() {
			return value, false, 0
		}
		element, changed, kept := limitValue(value.Elem(), maxChars)
		if !changed {
			return value, false, kept
		}
		out := reflect.New(value.Type().Elem())
		out.Elem().Set(element)
		return out, true, kept
	case reflect.Interface:
		if value.IsNil() {
			return value, false, 0
		}
		element, changed, kept := limitValue(value.Elem(), maxChars)
		if !changed {
			return value, false, kept
		}
		out := reflect.New(value.Type()).Elem()
		out.Set(element)
		return out, true, kept
	case reflect.Struct:
		out := reflect.New(value.Type()).Elem()
		out.Set(value)
		changed := false
		kept := 0
		for index := 0; index < value.NumField(); index++ {
			if !out.Field(index).CanSet() {
				continue
			}
			field, fieldChanged, fieldKept := limitValue(value.Field(index), maxChars)
			kept += fieldKept
			if fieldChanged {
				out.Field(index).Set(field)
				changed = true
			}
		}
		return out, changed, kept
	case reflect.Slice:
		if value.IsNil() {
			return value, false, 0
		}
		out := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		changed := false
		kept := 0
		for index := 0; index < value.Len(); index++ {
			item, itemChanged, itemKept := limitValue(value.Index(index), maxChars)
			kept += itemKept
			if itemChanged {
				changed = true
			}
			out.Index(index).Set(item)
		}
		return out, changed, kept
	case reflect.Map:
		if value.IsNil() {
			return value, false, 0
		}
		out := reflect.MakeMapWithSize(value.Type(), value.Len())
		changed := false
		kept := 0
		iter := value.MapRange()
		for iter.Next() {
			item, itemChanged, itemKept := limitValue(iter.Value(), maxChars)
			kept += itemKept
			if itemChanged {
				changed = true
			}
			out.SetMapIndex(iter.Key(), item)
		}
		return out, changed, kept
	default:
		return value, false, 0
	}
}
