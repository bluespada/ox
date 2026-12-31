package sessions

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

// Critical tier: durability. The mutants below break one branch each of the
// write path (append path, partial doc, turn duration, read gate) and prove a
// test catches it.

func TestShouldKeepPromptAndAnswerAcrossReopenWhenBothAppended(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	id := store.ID()
	if _, err := store.AppendMessage(ptrMessage(userMessage("ask")), &MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage(user) error = %v", err)
	}
	if _, err := store.AppendMessage(ptrMessage(assistantMessage("answer")), &MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage(assistant) error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(root, id, testOptions())
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()
	want := []protocol.Message{userMessage("ask"), assistantMessage("answer")}
	if got := reopened.Transcript(); !reflect.DeepEqual(got, want) {
		t.Fatalf("reopened Transcript() = %+v, want ask and answer", got)
	}
}

func TestShouldPersistTurnDurationAcrossReopen(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	id := store.ID()
	if _, err := store.AppendMessage(ptrMessage(userMessage("q")), &MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendMessage(ptrMessage(assistantMessage("a")), &MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetLastTurnDuration(5100); err != nil {
		t.Fatalf("SetLastTurnDuration() error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(root, id, testOptions())
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()
	entries := reopened.Entries()
	if len(entries) != 2 || entries[1].TurnMs != 5100 || entries[0].TurnMs != 0 {
		t.Fatalf("reopened turn durations = %d/%d, want 0/5100", entries[0].TurnMs, entries[1].TurnMs)
	}
}

func TestShouldNotAttachStoredTurnDurationToEarlierEntry(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	if _, err := store.AppendMessage(ptrMessage(userMessage("first")), &MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendMessage(ptrMessage(assistantMessage("second")), &MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetLastTurnDuration(2700); err != nil {
		t.Fatal(err)
	}
	entries := store.Entries()
	if entries[0].TurnMs != 0 {
		t.Fatalf("first entry TurnMs = %d, want 0 (duration belongs to the last entry)", entries[0].TurnMs)
	}
	if entries[1].TurnMs != 2700 {
		t.Fatalf("last entry TurnMs = %d, want 2700", entries[1].TurnMs)
	}
}

func TestShouldKeepPartialOnDiskWhenThrottledInMemory(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", StoreOptions{
		Clock:   testOptions().Clock,
		Rand:    testOptions().Rand,
		NoFsync: true,
	})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.SetPartial("first"); err != nil {
		t.Fatalf("SetPartial(first) error = %v", err)
	}
	if err := store.SetPartial("second"); err != nil {
		t.Fatalf("SetPartial(second) error = %v", err)
	}
	if got := store.Partial(); got != "second" {
		t.Fatalf("Partial() = %q, want second", got)
	}
	if got := store.readPartial(); got != "first" {
		t.Fatalf("persisted partial = %q, want first (throttled)", got)
	}
}

func TestShouldIgnoreZeroDurationWhenRecordingTurnDuration(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()
	if _, err := store.AppendMessage(ptrMessage(userMessage("q")), &MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetLastTurnDuration(0); err != nil {
		t.Fatalf("SetLastTurnDuration(0) error = %v", err)
	}
	if got := store.Entries()[0].TurnMs; got != 0 {
		t.Fatalf("TurnMs = %d, want 0 for a zero duration", got)
	}
}

func TestShouldFailSessionAfterStoragePoisonedWhenNextCommitRuns(t *testing.T) {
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
	if err := storage.Close(ctx); err != nil {
		t.Fatal(err)
	}
	err = session.Commit(ctx, func(tx *Tx) error {
		_, err := tx.AppendEntry(RootConversationID, &EntryDraft{Kind: "message"})
		return err
	})
	if err == nil {
		t.Fatal("Commit() error = nil, want ErrClosed from the storage")
	}
	next := session.Commit(ctx, func(tx *Tx) error { return nil })
	if next == nil || !errors.Is(next, ErrClosed) && session.Failed() == nil {
		t.Fatalf("next Commit() error = %v, want the session failed or closed", next)
	}
}
