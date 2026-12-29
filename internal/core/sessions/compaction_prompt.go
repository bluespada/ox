package sessions

import (
	"encoding/json"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/bluespada/ox/internal/protocol"
)

// SummarizePrompt splits one summarization into the system prompt and the
// request for the history, without the split-turn prefix that rides its own
// request.
func SummarizePrompt(prep *CompactionPreparation) (system, prompt string) {
	return SummarizePromptWith(prep, "")
}

// SummarizePromptWith builds the history summarization request and appends
// extra focus instructions to the summary prompt when given.
func SummarizePromptWith(prep *CompactionPreparation, focus string) (system, prompt string) {
	history := *prep
	history.TurnPrefix = nil
	history.IsSplitTurn = false
	return historyPrompt(&history, focus)
}

func historyPrompt(prep *CompactionPreparation, focus string) (system, prompt string) {
	instructions := summarizationPrompt
	if prep.PreviousSummary != "" {
		instructions = updateSummarizationPrompt
	}
	var b strings.Builder
	b.WriteString("<conversation>\n")
	b.WriteString(serializeConversation(prep.Messages))
	b.WriteString("\n</conversation>\n\n")
	if prep.PreviousSummary != "" {
		b.WriteString("<previous-summary>\n")
		b.WriteString(prep.PreviousSummary)
		b.WriteString("\n</previous-summary>\n\n")
	}
	b.WriteString(withFocus(instructions, focus))
	return summarizationSystemPrompt, b.String()
}

// withFocus appends the optional extra focus line to a compaction prompt.
func withFocus(prompt, focus string) string {
	focus = strings.TrimSpace(focus)
	if focus == "" {
		return prompt
	}
	return prompt + "\n\nAdditional focus: " + focus
}

func turnPrefixPromptFor(messages []protocol.Message, focus string) string {
	return withFocus("# Conversation\n"+serializeConversation(messages)+"\n\n# Instructions\n"+turnPrefixPrompt, focus)
}

func combineUsage(a, b *protocol.Usage) *protocol.Usage {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	total := *a
	total.Input += b.Input
	total.Output += b.Output
	total.CacheRead += b.CacheRead
	total.CacheWrite += b.CacheWrite
	total.TotalTokens += b.TotalTokens
	return &total
}

func serializeConversation(messages []protocol.Message) string {
	parts := make([]string, 0, len(messages))
	for i := range messages {
		message := &messages[i]
		switch message.Role {
		case protocol.RoleUser:
			if message.Text != "" {
				parts = append(parts, "[User]: "+message.Text)
			}
		case protocol.RoleAssistant:
			if message.Text != "" {
				parts = append(parts, "[Assistant]: "+message.Text)
			}
			if len(message.ToolCalls) > 0 {
				calls := make([]string, 0, len(message.ToolCalls))
				for _, call := range message.ToolCalls {
					calls = append(calls, call.Name+"("+string(call.Arguments)+")")
				}
				parts = append(parts, "[Assistant tool calls]: "+strings.Join(calls, "; "))
			}
		case protocol.RoleTool:
			if message.Text != "" {
				parts = append(parts, "[Tool result]: "+truncateToolResult(message.Text))
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

func truncateToolResult(text string) string {
	if len(text) <= compactionToolResultChars {
		return text
	}
	cut := compactionToolResultChars
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "\n\n[... " + itoa(len(text)-cut) + " more bytes truncated]"
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for value > 0 {
		i--
		digits[i] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[i:])
}

// extractFileOps records the file paths the session read and modified, so the
// summary can point the next model at the files that matter.
func extractFileOps(groups ...[]protocol.Message) (readFiles, modifiedFiles []string) {
	read := map[string]bool{}
	modified := map[string]bool{}
	for _, messages := range groups {
		for i := range messages {
			for _, call := range messages[i].ToolCalls {
				var args struct {
					Path string `json:"path"`
				}
				if json.Unmarshal(call.Arguments, &args) != nil || args.Path == "" {
					continue
				}
				switch call.Name {
				case "read":
					read[args.Path] = true
				case "write", "edit":
					modified[args.Path] = true
				}
			}
		}
	}
	for path := range modified {
		delete(read, path)
	}
	return sortedSet(read), sortedSet(modified)
}

func sortedSet(set map[string]bool) []string {
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// ShouldCompact reports whether used tokens exceed the auto-compaction
// threshold: triggerPercent of the usable input window, the context window
// minus the output budget. A non-positive usable window never triggers.
func ShouldCompact(used, maxContext, maxOutput, triggerPercent int) bool {
	usable := maxContext - maxOutput
	if usable <= 0 || triggerPercent <= 0 {
		return false
	}
	return used*100 > usable*triggerPercent
}

// ContextTokens estimates the active context's tokens with the chars/4
// heuristic.
func (s *Store) ContextTokens() int {
	entries, err := s.activeEntries()
	if err != nil {
		return 0
	}
	return estimateEntries(entries)
}

func formatFileOperations(read, modified []string) string {
	var sections []string
	if len(read) > 0 {
		sections = append(sections, "<read-files>\n"+strings.Join(read, "\n")+"\n</read-files>")
	}
	if len(modified) > 0 {
		sections = append(sections, "<modified-files>\n"+strings.Join(modified, "\n")+"\n</modified-files>")
	}
	if len(sections) == 0 {
		return ""
	}
	return "\n\n" + strings.Join(sections, "\n\n")
}

const (
	compactionSummaryPrefix = "The conversation history before this point was compacted into the following summary:\n\n<summary>\n"
	compactionSummarySuffix = "\n</summary>"

	summarizationSystemPrompt = "You are a context summarization assistant. Your task is to read a conversation between a user and an AI assistant, then produce a structured summary following the exact format specified.\n\nDo NOT continue the conversation. Do NOT respond to any questions in the conversation. ONLY output the structured summary."

	summarizationPrompt = `The messages above are a conversation to summarize. Create a structured context checkpoint summary that another LLM will use to continue the work.

Use this EXACT format:

## Goal
[What is the user trying to accomplish? Can be multiple items if the session covers different tasks.]

## Constraints & Preferences
- [Any constraints, preferences, or requirements mentioned by user]
- [Or "(none)" if none were mentioned]

## Progress
### Done
- [x] [Completed tasks/changes]

### In Progress
- [ ] [Current work]

### Blocked
- [Issues preventing progress, if any]

## Key Decisions
- **[Decision]**: [Brief rationale]

## Next Steps
1. [Ordered list of what should happen next]

## Critical Context
- [Any data, examples, or references needed to continue]
- [Or "(none)" if not applicable]

Keep each section concise. Preserve exact file paths, function names, and error messages.`

	updateSummarizationPrompt = `Update the existing structured summary with new information. RULES:
- PRESERVE all existing information from the previous summary
- ADD new progress, decisions, and context from the new messages
- UPDATE the Progress section: move items from "In Progress" to "Done" when completed
- UPDATE "Next Steps" based on what was accomplished
- PRESERVE exact file paths, function names, and error messages
- If something is no longer relevant, you may remove it

Use this EXACT format:

## Goal
[Preserve existing goals, add new ones if the task expanded]

## Constraints & Preferences
- [Preserve existing, add new ones discovered]

## Progress
### Done
- [x] [Include previously done items AND newly completed items]

### In Progress
- [ ] [Current work - update based on progress]

### Blocked
- [Current blockers - remove if resolved]

## Key Decisions
- **[Decision]**: [Brief rationale] (preserve all previous, add new)

## Next Steps
1. [Update based on current state]

## Critical Context
- [Preserve important context, add new if needed]

Keep each section concise. Preserve exact file paths, function names, and error messages.`

	turnPrefixPrompt = `The messages above are earlier context from an ongoing conversation. Later messages are stored separately and do not need to be reconstructed.

Create a concise checkpoint of the user's request and the progress shown above. This checkpoint will be placed before the later messages so the conversation can continue with the necessary context.

## Original Request
[What did the user ask for?]

## Progress So Far
- [Key decisions and work completed in these messages]

## Context Needed to Continue
- [Information from these messages needed to understand the later work]

Only summarize information explicitly present above. Do not infer or recreate later messages.`
)
