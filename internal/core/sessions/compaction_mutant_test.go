package sessions

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func TestShouldLeaveContextUntouchedWhenCheckpointCommitFails(t *testing.T) {
	dir := t.TempDir()
	storage, err := OpenJSONL(dir, JSONLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})
	if err := storage.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	before := []transport.Message{
		compactionMessage(transport.RoleUser, longText(2000)),
		compactionMessage(transport.RoleAssistant, longText(2000)),
		compactionMessage(transport.RoleUser, "tail"),
	}
	for i := range before {
		if _, err := store.AppendMessage(&before[i], MessageMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	mainPath := filepath.Join(store.Dir(), mainFileName)
	confirmed, err := os.ReadFile(mainPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(mainPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(mainPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Compact(context.Background(), 1, &fixedSummarizer{text: "summary"}); err == nil {
		t.Fatal("Compact() error = nil, want the failed checkpoint commit reported")
	}
	if err := os.Remove(mainPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mainPath, confirmed, 0o600); err != nil {
		t.Fatal(err)
	}
	sessionsRoot := filepath.Dir(filepath.Dir(store.Dir()))
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(sessionsRoot, id, StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore() after restore error = %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if got := reopened.Transcript(); len(got) != len(before) {
		t.Fatalf("transcript after failed checkpoint = %d messages, want %d unchanged", len(got), len(before))
	}
}

func TestShouldNotPersistCheckpointWhenContextCanceledBeforeCommit(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(transport.RoleUser, longText(400)),
		compactionMessage(transport.RoleAssistant, longText(400)),
	)
	ctx, cancel := context.WithCancel(context.Background())
	summarizer := cancelingSummarizer{cancel: cancel}
	if _, err := store.Compact(ctx, 1, summarizer); !errors.Is(err, context.Canceled) {
		t.Fatalf("Compact() error = %v, want context.Canceled", err)
	}
	if got := len(store.Entries()); got != 2 {
		t.Fatalf("entries = %d, want the store unchanged after a canceled compaction", got)
	}
}

type cancelingSummarizer struct{ cancel context.CancelFunc }

func (s cancelingSummarizer) Summarize(_ context.Context, _, _ string) (string, *transport.Usage, error) {
	s.cancel()
	return "summary that must not persist", nil, nil
}

func TestShouldIncludeTurnPrefixMessagesWhenCutSplitsATurn(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(transport.RoleUser, longText(200)),
		compactionMessage(transport.RoleAssistant, longText(200)),
		compactionMessage(transport.RoleUser, "big turn"),
		compactionMessage(transport.RoleAssistant, longText(8000)),
		compactionMessage(transport.RoleAssistant, longText(8000)),
	)
	summarizer := &fixedSummarizer{text: "part"}
	if _, err := store.Compact(context.Background(), 1, summarizer); err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	if len(summarizer.prompts) != 2 {
		t.Fatalf("summarizer calls = %d, want history and turn-prefix", len(summarizer.prompts))
	}
	if strings.Contains(summarizer.prompts[0], "big turn") {
		t.Fatalf("history prompt = %q, want the split turn excluded from the history summary", summarizer.prompts[0])
	}
	if !strings.Contains(summarizer.prompts[1], "big turn") {
		t.Fatalf("turn-prefix prompt = %q, want the current turn's start included", summarizer.prompts[1])
	}
}
