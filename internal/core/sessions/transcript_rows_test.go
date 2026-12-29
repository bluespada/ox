package sessions

import (
	"context"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

func TestShouldCountCompactionRowAsSupersededWhenSecondCompactionRuns(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(4000)),
		compactionMessage(protocol.RoleAssistant, longText(4000)),
		compactionMessage(protocol.RoleUser, "tail question"),
		compactionMessage(protocol.RoleAssistant, "tail answer"),
	)
	if _, err := store.Compact(context.Background(), 4, &fixedSummarizer{text: "first summary"}); err != nil {
		t.Fatalf("first Compact() error = %v", err)
	}
	for _, message := range []protocol.Message{
		compactionMessage(protocol.RoleUser, longText(4000)),
		compactionMessage(protocol.RoleAssistant, longText(4000)),
		compactionMessage(protocol.RoleUser, longText(4000)),
	} {
		if _, err := store.AppendMessage(&message, &MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage() error = %v", err)
		}
	}

	second, err := store.Compact(context.Background(), 4, &fixedSummarizer{text: "second summary"})
	if err != nil {
		t.Fatalf("second Compact() error = %v", err)
	}

	if second.DroppedRows != 5 {
		t.Fatalf("second DroppedRows = %d, want 5 (the first compaction row plus four superseded rows)", second.DroppedRows)
	}
}

func TestShouldCountNoticeRowAsSupersededWhenCompactionCutsPastIt(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(4000)),
		compactionMessage(protocol.RoleAssistant, longText(4000)),
	)
	if _, err := store.StageNotice(NoticeWarn, "aborted"); err != nil {
		t.Fatalf("StageNotice() error = %v", err)
	}
	if err := store.CommitTurn(); err != nil {
		t.Fatalf("CommitTurn() error = %v", err)
	}
	for _, message := range []protocol.Message{
		compactionMessage(protocol.RoleUser, longText(4000)),
		compactionMessage(protocol.RoleAssistant, longText(4000)),
	} {
		if _, err := store.AppendMessage(&message, &MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage() error = %v", err)
		}
	}

	result, err := store.Compact(context.Background(), 4, &fixedSummarizer{text: "summary"})
	if err != nil {
		t.Fatalf("Compact() error = %v", err)
	}

	if result.DroppedRows != 4 {
		t.Fatalf("DroppedRows = %d, want 4 (two user rows, one assistant row, and the notice row superseded)", result.DroppedRows)
	}
}

func TestShouldCountReasoningOnlyAssistantRowAsSupersededWhenCompactionCutsPastIt(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(4000)),
		protocol.Message{Role: protocol.RoleAssistant, Reasoning: longText(4000)},
		compactionMessage(protocol.RoleUser, longText(4000)),
	)

	result, err := store.Compact(context.Background(), 4, &fixedSummarizer{text: "summary"})
	if err != nil {
		t.Fatalf("Compact() error = %v", err)
	}

	if result.DroppedRows != 2 {
		t.Fatalf("DroppedRows = %d, want 2 (the user row and the reasoning-only assistant row superseded)", result.DroppedRows)
	}
}

func TestShouldReportSameTranscriptItemsAsReplayWhenDroppedRowsAreApplied(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(4000)),
		compactionMessage(protocol.RoleAssistant, longText(4000)),
		compactionMessage(protocol.RoleUser, "tail question"),
		compactionMessage(protocol.RoleAssistant, "tail answer"),
	)
	before := TranscriptRows(store.Entries())
	result, err := store.Compact(context.Background(), 4, &fixedSummarizer{text: "summary"})
	if err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	remaining := before[result.DroppedRows:]

	replayed := TranscriptRows(store.ActiveEntries())

	if len(replayed) != len(remaining)+1 || replayed[0].Kind != protocol.TranscriptCompaction {
		t.Fatalf("replayed rows = %+v, want the compaction row plus the %d kept rows", replayed, len(remaining))
	}
	if replayed[0].Text != "summary" {
		t.Fatalf("replayed compaction row text = %q, want summary", replayed[0].Text)
	}
	if replayed[1].Text != remaining[0].Text || replayed[len(replayed)-1].Text != remaining[len(remaining)-1].Text {
		t.Fatalf("replayed kept rows = %+v, want the %d rows left after dropping %d", replayed[1:], len(remaining), result.DroppedRows)
	}
}

func TestShouldProjectCompactionTokensAfterIntoTranscriptRow(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(4000)),
		compactionMessage(protocol.RoleAssistant, longText(4000)),
		compactionMessage(protocol.RoleUser, "tail question"),
		compactionMessage(protocol.RoleAssistant, "tail answer"),
	)
	result, err := store.Compact(context.Background(), 4, &fixedSummarizer{text: "summary"})
	if err != nil {
		t.Fatalf("Compact() error = %v", err)
	}

	rows := TranscriptRows(store.ActiveEntries())
	if len(rows) == 0 {
		t.Fatal("TranscriptRows() = empty, want the compaction row first")
	}
	if rows[0].Kind != protocol.TranscriptCompaction {
		t.Fatalf("first row kind = %q, want %q", rows[0].Kind, protocol.TranscriptCompaction)
	}
	if rows[0].TokensBefore != int64(result.TokensBefore) || rows[0].TokensAfter != int64(result.TokensAfter) {
		t.Fatalf("row tokens = %d -> %d, want %d -> %d", rows[0].TokensBefore, rows[0].TokensAfter, result.TokensBefore, result.TokensAfter)
	}
}
