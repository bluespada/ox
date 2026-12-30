package sessions

import (
	"context"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

// TestJSONLStorageConformance holds the single-file JSONL backend to the same
// observable contract as MemoryStorage.
func TestJSONLStorageConformance(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/session.jsonl"
	storage, err := OpenJSONL(path, JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	t.Cleanup(func() { _ = storage.Close(ctx) })
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})
	if result, err := storage.Commit(ctx, [][]StorageWrite{{StorageWrite{Type: WriteConversation, Conversation: &ConversationRecord{ID: RootConversationID}}}}, func(int, Seq) {}); err != nil || result.Refused == nil {
		t.Fatalf("duplicate conversation commit = %+v, %v, want refusal", result, err)
	}
	firstID, _ := storage.MintID(ctx)
	first := EntryRecord{ID: EntryID(firstID), ConversationID: RootConversationID, Kind: "message", Model: []protocol.Message{userMessage("one")}}
	secondID, _ := storage.MintID(ctx)
	second := EntryRecord{ID: EntryID(secondID), ConversationID: RootConversationID, Kind: "message", Model: []protocol.Message{assistantMessage("two")}}
	commitWrites(t, storage, StorageWrite{Type: WriteEntry, Entry: &first}, StorageWrite{Type: WriteEntry, Entry: &second})
	page, err := storage.ScanEntries(ctx, EntryQuery{ConversationID: RootConversationID, Order: Ascending}, 10, nil)
	if err != nil || len(page.Items) != 2 || page.Items[0].ID != first.ID || page.Items[1].ID != second.ID {
		t.Fatalf("ScanEntries() = %+v, %v", page.Items, err)
	}
	if err := storage.Close(ctx); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	reopened, err := OpenJSONL(path, JSONLOptions{})
	if err != nil {
		t.Fatalf("reopen error = %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close(ctx) })
	reopenedPage, err := reopened.ScanEntries(ctx, EntryQuery{ConversationID: RootConversationID, Order: Ascending}, 10, nil)
	if err != nil || len(reopenedPage.Items) != 2 || reopenedPage.Items[0].ID != first.ID || reopenedPage.Items[1].ID != second.ID {
		t.Fatalf("reopened ScanEntries() = %+v, %v", reopenedPage.Items, err)
	}
	// Refused batch stops later batches and stores the earlier one.
	thirdID, _ := reopened.MintID(ctx)
	third := EntryRecord{ID: EntryID(thirdID), ConversationID: RootConversationID, Kind: "message", Model: []protocol.Message{userMessage("three")}}
	dup := ConversationRecord{ID: RootConversationID}
	result, err := reopened.Commit(ctx, [][]StorageWrite{
		{StorageWrite{Type: WriteEntry, Entry: &third}},
		{StorageWrite{Type: WriteConversation, Conversation: &dup}},
		{StorageWrite{Type: WriteEntry, Entry: &EntryRecord{ID: EntryID(999), ConversationID: RootConversationID, Kind: "message"}}},
	}, func(int, Seq) {})
	if err != nil || result.Stored != 1 || result.Refused == nil {
		t.Fatalf("Commit() partial refusal = %+v, %v, want stored 1 and a refusal", result, err)
	}
	if got, err := reopened.Entry(ctx, third.ID); err != nil || got == nil {
		t.Fatalf("Entry(third) = %+v, %v, want stored", got, err)
	}
	if got, err := reopened.Entry(ctx, 999); err != nil || got != nil {
		t.Fatalf("Entry(after refusal) = %+v, %v, want nil", got, err)
	}
}
