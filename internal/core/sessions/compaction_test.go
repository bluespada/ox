package sessions

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/bluespada/ox/internal/protocol"
)

func compactionMessage(role protocol.Role, text string) protocol.Message {
	return protocol.Message{Role: role, Text: text}
}

func storeWithMessages(t *testing.T, messages ...protocol.Message) *Store {
	t.Helper()
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	for i := range messages {
		if _, err := store.AppendMessage(&messages[i], &MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage(%d) error = %v", i, err)
		}
	}
	return store
}

// longText builds text of exactly n runes, so the chars/4 estimate is exact.
func longText(n int) string { return strings.Repeat("a", n) }

type fixedSummarizer struct {
	text    string
	usage   *protocol.Usage
	err     error
	systems []string
	prompts []string
}

func (s *fixedSummarizer) Summarize(_ context.Context, system, prompt string) (string, *protocol.Usage, error) {
	s.systems = append(s.systems, system)
	s.prompts = append(s.prompts, prompt)
	return s.text, s.usage, s.err
}

func TestShouldCompactNothingWhenSessionIsEmpty(t *testing.T) {
	store := storeWithMessages(t)
	_, err := store.PrepareCompaction(20000)
	if !errors.Is(err, ErrNothingToCompact) {
		t.Fatalf("PrepareCompaction() error = %v, want ErrNothingToCompact", err)
	}
}

func TestShouldCompactNothingWhenSessionWasJustCompacted(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(400)),
		compactionMessage(protocol.RoleAssistant, longText(400)),
	)
	if _, err := store.Compact(context.Background(), 1, &fixedSummarizer{text: "summary"}); err != nil {
		t.Fatalf("first Compact() error = %v", err)
	}
	if _, err := store.PrepareCompaction(20000); !errors.Is(err, ErrNothingToCompact) {
		t.Fatalf("PrepareCompaction() after compaction error = %v, want ErrNothingToCompact", err)
	}
}

func TestShouldKeepRecentMessagesWhenCutPointReached(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(400)),
		compactionMessage(protocol.RoleAssistant, longText(400)),
		compactionMessage(protocol.RoleUser, longText(400)),
		compactionMessage(protocol.RoleAssistant, longText(400)),
	)
	prep, err := store.PrepareCompaction(100)
	if err != nil {
		t.Fatalf("PrepareCompaction() error = %v", err)
	}
	if len(prep.Messages) != 2 {
		t.Fatalf("Messages = %d, want the first two entries summarized", len(prep.Messages))
	}
	if prep.Messages[0].Text != longText(400) || prep.Messages[1].Text != longText(400) {
		t.Fatalf("Messages = %+v, want the two oldest messages", prep.Messages)
	}
}

func TestShouldNeverCutAtAToolResult(t *testing.T) {
	call := protocol.Message{
		Role:      protocol.RoleAssistant,
		ToolCalls: []protocol.ToolCall{{ID: "1", Name: "shell", Arguments: []byte(`{"command":"ls"}`)}},
	}
	result := protocol.Message{Role: protocol.RoleTool, ToolCallID: "1", ToolName: "shell", Text: longText(2000)}
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(2000)),
		compactionMessage(protocol.RoleAssistant, longText(2000)),
		compactionMessage(protocol.RoleUser, "latest"),
		call,
		result,
	)
	prep, err := store.PrepareCompaction(10)
	if err != nil {
		t.Fatalf("PrepareCompaction() error = %v", err)
	}
	kept := store.Transcript()
	toolIndex := -1
	for i, message := range kept {
		if message.Role == protocol.RoleTool {
			toolIndex = i
			break
		}
	}
	if toolIndex < 0 {
		t.Fatalf("kept transcript = %+v, want the tool result kept after a valid cut", kept)
	}
	if kept[toolIndex-1].Role != protocol.RoleAssistant || len(kept[toolIndex-1].ToolCalls) == 0 {
		t.Fatalf("kept messages = %+v, want the tool call immediately before its result", kept)
	}
	if prep.FirstKeptEntry == 0 {
		t.Fatal("FirstKeptEntry = 0, want the entry id the cut kept from")
	}
}

func TestShouldSummarizeWithPreviousSummaryWhenOneExists(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(400)),
		compactionMessage(protocol.RoleAssistant, longText(400)),
	)
	summarizer := &fixedSummarizer{text: "## Goal\nfirst"}
	if _, err := store.Compact(context.Background(), 100, summarizer); err != nil {
		t.Fatalf("first Compact() error = %v", err)
	}
	if _, err := store.AppendMessage(&protocol.Message{Role: protocol.RoleUser, Text: "next"}, &MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	if _, err := store.AppendMessage(&protocol.Message{Role: protocol.RoleAssistant, Text: longText(800)}, &MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	prep, err := store.PrepareCompaction(100)
	if err != nil {
		t.Fatalf("PrepareCompaction() error = %v", err)
	}
	if !strings.Contains(prep.PreviousSummary, "## Goal\nfirst") {
		t.Fatalf("PreviousSummary = %q, want the prior summary", prep.PreviousSummary)
	}
	_, prompt := SummarizePrompt(&prep)
	if !strings.Contains(prompt, "<previous-summary>") {
		t.Fatalf("prompt = %q, want a previous-summary block", prompt)
	}
	if !strings.Contains(prompt, "PRESERVE all existing information") {
		t.Fatalf("prompt = %q, want the update instructions", prompt)
	}
}

func TestShouldDropSupersededMessagesFromTranscriptAfterCompaction(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, "old question"),
		compactionMessage(protocol.RoleAssistant, "old answer"),
		compactionMessage(protocol.RoleUser, "new question"),
		compactionMessage(protocol.RoleAssistant, "new answer"),
	)
	if _, err := store.Compact(context.Background(), 4, &fixedSummarizer{text: "## Goal\nkeep the tests green"}); err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	transcript := store.Transcript()
	if len(transcript) != 3 {
		t.Fatalf("Transcript() = %d messages, want summary plus the two new ones", len(transcript))
	}
	if !strings.Contains(transcript[0].Text, "## Goal") {
		t.Fatalf("Transcript()[0] = %q, want the summary", transcript[0].Text)
	}
	if transcript[1].Text != "new question" || transcript[2].Text != "new answer" {
		t.Fatalf("Transcript()[1:] = %+v, want the kept tail", transcript[1:])
	}
}

func TestShouldWriteNothingWhenSummarizerFails(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(400)),
		compactionMessage(protocol.RoleAssistant, longText(400)),
	)
	before := store.Entries()
	_, err := store.Compact(context.Background(), 100, &fixedSummarizer{err: errors.New("provider down")})
	if err == nil || err.Error() != "provider down" {
		t.Fatalf("Compact() error = %v, want provider down", err)
	}
	after := store.Entries()
	if len(after) != len(before) {
		t.Fatalf("entries = %d after failure, want %d: a failed summary must not persist", len(after), len(before))
	}
}

func TestShouldAppendFileListsToSummaryWhenFilesWereTouched(t *testing.T) {
	call := protocol.Message{
		Role: protocol.RoleAssistant,
		ToolCalls: []protocol.ToolCall{
			{ID: "1", Name: "read", Arguments: []byte(`{"path":"a.go"}`)},
			{ID: "2", Name: "edit", Arguments: []byte(`{"path":"b.go"}`)},
			{ID: "3", Name: "read", Arguments: []byte(`{"path":"b.go"}`)},
		},
	}
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(400)),
		call,
		compactionMessage(protocol.RoleAssistant, "I edited b"),
		compactionMessage(protocol.RoleUser, longText(400)),
	)
	result, err := store.Compact(context.Background(), 100, &fixedSummarizer{text: "## Goal"})
	if err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	if got := result.ReadFiles; len(got) != 1 || got[0] != "a.go" {
		t.Fatalf("ReadFiles = %v, want only a.go (b.go was modified)", got)
	}
	if got := result.ModifiedFiles; len(got) != 1 || got[0] != "b.go" {
		t.Fatalf("ModifiedFiles = %v, want b.go", got)
	}
	if !strings.Contains(result.Summary, "<read-files>\na.go\n</read-files>") {
		t.Fatalf("Summary = %q, want a read-files block", result.Summary)
	}
	if !strings.Contains(result.Summary, "<modified-files>\nb.go\n</modified-files>") {
		t.Fatalf("Summary = %q, want a modified-files block", result.Summary)
	}
}

func TestShouldCountKeptTranscriptRowsNotModelMessagesWhenToolEntriesKept(t *testing.T) {
	call := protocol.Message{
		Role:      protocol.RoleAssistant,
		ToolCalls: []protocol.ToolCall{{ID: "1", Name: "shell", Arguments: []byte(`{}`)}},
	}
	result := protocol.Message{Role: protocol.RoleTool, ToolCallID: "1", ToolName: "shell", Text: "out"}
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(4000)),
		compactionMessage(protocol.RoleAssistant, longText(4000)),
		compactionMessage(protocol.RoleUser, "turn"),
		call,
		result,
	)
	compacted, err := store.Compact(context.Background(), 1, &fixedSummarizer{text: "summary"})
	if err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	// The cut lands on the assistant tool call, so the kept tail holds two
	// model messages (the call and its result) and the three leading rows
	// before the cut are the ones the screen drops.
	if compacted.KeptMessages != 2 {
		t.Fatalf("KeptMessages = %d, want 2 kept model messages", compacted.KeptMessages)
	}
	if compacted.DroppedRows != 3 {
		t.Fatalf("DroppedRows = %d, want the three leading rows superseded", compacted.DroppedRows)
	}
	active := store.ActiveEntries()
	if rows := len(replayRows(active)); rows != 2 {
		t.Fatalf("replayed rows = %d, want the compact row plus the one tool result row", rows)
	}
}

// replayRows counts the transcript rows a screen draws for saved entries: a
// compaction entry draws one row, a tool message one, a user one, and an
// assistant entry only when it carries text.
func replayRows(saved []Entry) []string {
	var rows []string
	for i := range saved {
		entry := &saved[i]
		if entry.Compaction != nil {
			rows = append(rows, "compact")
			continue
		}
		if entry.Message == nil {
			continue
		}
		switch entry.Message.Role {
		case protocol.RoleUser:
			rows = append(rows, entry.Message.Text)
		case protocol.RoleAssistant:
			if entry.Message.Text != "" {
				rows = append(rows, entry.Message.Text)
			}
		case protocol.RoleTool:
			rows = append(rows, entry.Message.Text)
		}
	}
	return rows
}

func TestShouldReportTokenCountsAroundCompaction(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(4000)),
		compactionMessage(protocol.RoleAssistant, longText(4000)),
		compactionMessage(protocol.RoleUser, "tail"),
	)
	result, err := store.Compact(context.Background(), 100, &fixedSummarizer{text: "summary"})
	if err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	if result.TokensBefore != 2001 {
		t.Fatalf("TokensBefore = %d, want 2001", result.TokensBefore)
	}
	if result.TokensAfter <= 0 || result.TokensAfter >= result.TokensBefore {
		t.Fatalf("TokensAfter = %d, want a positive count under %d", result.TokensAfter, result.TokensBefore)
	}
}

func TestShouldSplitTurnWhenCutFallsInsideATurn(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(200)),
		compactionMessage(protocol.RoleAssistant, longText(200)),
		compactionMessage(protocol.RoleUser, "big turn"),
		compactionMessage(protocol.RoleAssistant, longText(4000)),
		compactionMessage(protocol.RoleAssistant, longText(4000)),
		compactionMessage(protocol.RoleAssistant, "still same turn"),
	)
	prep, err := store.PrepareCompaction(1)
	if err != nil {
		t.Fatalf("PrepareCompaction() error = %v", err)
	}
	if !prep.IsSplitTurn {
		t.Fatalf("IsSplitTurn = false, want the cut inside the big turn")
	}
	if len(prep.TurnPrefix) == 0 {
		t.Fatal("TurnPrefix is empty, want the part of the split turn before the cut")
	}
	summarizer := &fixedSummarizer{text: "part"}
	if _, err := store.Compact(context.Background(), 1, summarizer); err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	if len(summarizer.prompts) != 2 {
		t.Fatalf("summarizer calls = %d, want history plus turn-prefix requests", len(summarizer.prompts))
	}
	if !strings.Contains(summarizer.prompts[1], "earlier context from an ongoing conversation") {
		t.Fatalf("turn-prefix prompt = %q, want the turn-prefix instructions", summarizer.prompts[1])
	}
}

func TestShouldTruncateLongToolResultsInSummaryPrompt(t *testing.T) {
	long := longText(3000)
	call := protocol.Message{Role: protocol.RoleAssistant, ToolCalls: []protocol.ToolCall{{ID: "1", Name: "shell", Arguments: []byte(`{}`)}}}
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, "run"),
		call,
		protocol.Message{Role: protocol.RoleTool, ToolCallID: "1", ToolName: "shell", Text: long},
		compactionMessage(protocol.RoleAssistant, "done"),
		compactionMessage(protocol.RoleUser, "next"),
	)
	prep, err := store.PrepareCompaction(1)
	if err != nil {
		t.Fatalf("PrepareCompaction() error = %v", err)
	}
	_, prompt := SummarizePrompt(&prep)
	if strings.Contains(prompt, long) {
		t.Fatal("prompt contains the untruncated tool result, want it truncated to the summary bound")
	}
	if !strings.Contains(prompt, "[... 1000 more bytes truncated]") {
		t.Fatalf("prompt = %q, want the truncation marker for the hidden 1000 bytes", prompt)
	}
}

func TestShouldNotSplitRuneWhenTruncatingMultiByteToolResult(t *testing.T) {
	text := strings.Repeat("é", 1500)
	truncated := truncateToolResult(text)
	if !utf8.ValidString(truncated) {
		t.Fatalf("truncateToolResult produced invalid UTF-8 for a multibyte result")
	}
	if !strings.Contains(truncated, "more bytes truncated") {
		t.Fatalf("truncated = %q, want the truncation marker", truncated)
	}
}

func TestShouldReportShouldCompactAgainstUsableWindow(t *testing.T) {
	if ShouldCompact(84, 100000, 10000, 85) {
		t.Fatal("ShouldCompact(84 of 90000 usable at 85%) = true, want false")
	}
	if !ShouldCompact(76501, 100000, 10000, 85) {
		t.Fatal("ShouldCompact(76501 of 90000 usable at 85%) = false, want true")
	}
	if ShouldCompact(99999, 0, 0, 85) {
		t.Fatal("ShouldCompact with an unknown window = true, want false")
	}
	if ShouldCompact(99999, 100000, 0, 0) {
		t.Fatal("ShouldCompact with a zero trigger = true, want false")
	}
}
