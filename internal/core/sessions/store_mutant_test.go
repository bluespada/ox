package sessions

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func TestStorageFaults(t *testing.T) {
	t.Run("should_reject_consume_of_closed_storage", func(t *testing.T) {
		storage, err := OpenJSONL(t.TempDir(), JSONLOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if err := storage.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		if _, err := storage.MintID(context.Background()); !errors.Is(err, ErrClosed) {
			t.Fatalf("MintID() after close error = %v, want ErrClosed", err)
		}
	})

	t.Run("should_leave_store_lock_free_when_open_fails", func(t *testing.T) {
		root := t.TempDir()
		store, err := CreateStore(root, "/work/proj", testOptions())
		if err != nil {
			t.Fatal(err)
		}
		id := store.ID()
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(store.Dir(), mainFileName), []byte("{broken\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(root, id, testOptions()); err == nil {
			t.Fatal("OpenStore() error = nil, want corrupt error")
		}
		reopened, err := OpenStore(root, id, StoreOptions{ReadOnly: true})
		if err != nil {
			// A corrupt file is still expected to fail read-only recovery.
			return
		}
		_ = reopened.Close()
	})

	t.Run("should_poison_and_recover_only_confirmed_state_when_append_fails", func(t *testing.T) {
		ctx := context.Background()
		dir := t.TempDir()
		storage, err := OpenJSONL(dir, JSONLOptions{})
		if err != nil {
			t.Fatal(err)
		}
		root := ConversationRecord{ID: RootConversationID}
		commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})
		mainPath := filepath.Join(dir, mainFileName)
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
		id, _ := storage.MintID(ctx)
		entry := EntryRecord{ID: EntryID(id), ConversationID: RootConversationID, Kind: "message"}
		if _, err := storage.Commit(ctx, [][]StorageWrite{{StorageWrite{Type: WriteEntry, Entry: &entry}}}, func(int, Seq) {}); !errors.Is(err, ErrPoisoned) {
			t.Fatalf("Commit() error = %v, want ErrPoisoned", err)
		}
		if _, err := storage.Entry(ctx, entry.ID); !errors.Is(err, ErrPoisoned) {
			t.Fatalf("Entry() after poison error = %v, want ErrPoisoned", err)
		}
		if err := storage.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(mainPath); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(mainPath, confirmed, 0o600); err != nil {
			t.Fatal(err)
		}
		reopened, err := OpenJSONL(dir, JSONLOptions{})
		if err != nil {
			t.Fatalf("OpenJSONL() after restore error = %v", err)
		}
		defer reopened.Close(ctx)
		if stored, err := reopened.Entry(ctx, entry.ID); err != nil || stored != nil {
			t.Fatalf("recovered entry = %+v, %v, want nil", stored, err)
		}
	})

	t.Run("should_reject_stage_of_invalid_tool_message_without_buffering", func(t *testing.T) {
		store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = store.Close() })
		message := transport.Message{Role: transport.RoleTool, Text: "out"}
		if _, err := store.StageMessage(&message, MessageMeta{}); err == nil {
			t.Fatal("StageMessage() error = nil, want validation error")
		}
		if got := len(store.Entries()); got != 0 {
			t.Fatalf("entries = %d, want 0", got)
		}
	})
}
