package sessions

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

// Phase 5: reopening a session after an abrupt stop recovers the complete
// committed prefix and keeps the visible state consistent with it.

func TestShouldRecoverCommittedPrefixWhenLastLineIsTorn(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", StoreOptions{
		Clock: testOptions().Clock,
		Rand:  testOptions().Rand,
	})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	id := store.ID()
	for _, text := range []string{"one", "two"} {
		if _, err := store.AppendMessage(ptrMessage(userMessage(text)), &MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage(%s) error = %v", text, err)
		}
	}
	path := store.Path()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("{\"format\":1,\"type\":\"commit\""); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()

	reopened, err := OpenStore(root, id, testOptions())
	if err != nil {
		t.Fatalf("OpenStore() after torn tail error = %v", err)
	}
	defer func() { _ = reopened.Close() }()
	want := []protocol.Message{userMessage("one"), userMessage("two")}
	if got := reopened.Transcript(); len(got) != len(want) || got[0].Text != "one" || got[1].Text != "two" {
		t.Fatalf("reopened Transcript() = %+v, want one and two", got)
	}
}

func TestShouldKeepVisibleDocumentStateAfterPruneWhenReopened(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, longText(4000)),
		compactionMessage(protocol.RoleAssistant, longText(4000)),
		compactionMessage(protocol.RoleUser, "tail question"),
		compactionMessage(protocol.RoleAssistant, "tail answer"),
	)
	if _, err := store.Compact(context.Background(), 4, &fixedSummarizer{text: "summary"}); err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	root := filepath.Dir(store.Dir())
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(root, store.ID(), testOptions())
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()
	transcript := reopened.Transcript()
	if len(transcript) != 3 || !strings.Contains(transcript[0].Text, "summary") || transcript[1].Text != "tail question" || transcript[2].Text != "tail answer" {
		t.Fatalf("reopened Transcript() = %+v, want summary and kept tail", transcript)
	}
}

func TestShouldLeaveSessionHealthyWhenReadFailsWithRequestError(t *testing.T) {
	storage, err := openTestJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	session := NewSession(storage, SessionOptions{})
	defer func() { _ = session.Close(context.Background()) }()
	ctx := context.Background()
	if err := session.Commit(ctx, func(tx *Tx) error {
		_, err := tx.CreateRootConversation()
		return err
	}); err != nil {
		t.Fatal(err)
	}

	readErr := session.Commit(ctx, func(tx *Tx) error {
		_, err := tx.LatestHeadMarker(999)
		return err
	})
	var request *StorageRequestError
	if !errors.As(readErr, &request) {
		t.Fatalf("Commit() reading an unknown conversation error = %v, want StorageRequestError", readErr)
	}
	if err := session.Commit(ctx, func(tx *Tx) error {
		_, err := tx.AppendEntry(RootConversationID, &EntryDraft{Kind: "message"})
		return err
	}); err != nil {
		t.Fatalf("Commit() after a failed read error = %v, want the session still healthy", err)
	}
}

func TestShouldFailSessionWhenStorageCommitReturnsError(t *testing.T) {
	storage, err := openTestJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	session := NewSession(storage, SessionOptions{})
	cleanup := func() { _ = session.Close(context.Background()) }
	defer cleanup()
	ctx := context.Background()
	if err := session.Commit(ctx, func(tx *Tx) error {
		_, err := tx.CreateRootConversation()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := storage.Close(ctx); err != nil {
		t.Fatal(err)
	}
	commitErr := session.Commit(ctx, func(tx *Tx) error {
		_, err := tx.AppendEntry(RootConversationID, &EntryDraft{Kind: "message"})
		return err
	})
	if commitErr == nil {
		t.Fatal("Commit() on closed storage error = nil, want a storage error")
	}
	if session.Failed() == nil {
		t.Fatal("session.Failed() = nil, want the storage error recorded")
	}
	if _, err := storage.Entry(ctx, 1); err == nil {
		t.Fatal("storage still open, expected the closed error before the session check")
	}
}
