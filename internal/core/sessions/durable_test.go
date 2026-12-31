package sessions

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
)

// Durability contract: every entry is on disk before its call returns, so a
// process that dies after any committed step keeps it, and a reopened store
// exposes the same transcript.

func TestShouldKeepCommittedEntriesAfterAbruptCloseWithoutCleanClose(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	id := store.ID()
	if _, err := store.AppendMessage(ptrMessage(userMessage("hi")), &MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	if _, err := store.AppendMessage(ptrMessage(assistantMessage("done")), &MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	// No Close: simulate a crash by opening a reader over the same file.
	reopened, err := OpenStore(root, id, StoreOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })

	want := []protocol.Message{userMessage("hi"), assistantMessage("done")}
	if got := reopened.Transcript(); !reflect.DeepEqual(got, want) {
		t.Fatalf("reopened Transcript() = %+v, want %+v", got, want)
	}
}

func TestShouldKeepPromptWhenStepCommitNeverHappens(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	id := store.ID()
	if _, err := store.AppendMessage(ptrMessage(userMessage("hi")), &MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	reopened, err := OpenStore(root, id, StoreOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()
	entries := reopened.Entries()
	if len(entries) != 1 || entries[0].Message == nil || entries[0].Message.Text != "hi" {
		t.Fatalf("reopened Entries() = %+v, want the durable prompt", entries)
	}
}

func TestShouldPersistPartialTextAcrossReopen(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	id := store.ID()
	if err := store.SetPartial("half an answer"); err != nil {
		t.Fatalf("SetPartial() error = %v", err)
	}
	reopened, err := OpenStore(root, id, StoreOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()
	if got := reopened.Partial(); got != "half an answer" {
		t.Fatalf("Partial() after reopen = %q, want half an answer", got)
	}
}

func TestShouldClearPartialWhenStepCommits(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if err := store.SetPartial("half"); err != nil {
		t.Fatalf("SetPartial() error = %v", err)
	}
	if err := store.ClearPartial(); err != nil {
		t.Fatalf("ClearPartial() error = %v", err)
	}
	id := store.ID()
	reopened, err := OpenStore(root, id, StoreOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()
	if got := reopened.Partial(); got != "" {
		t.Fatalf("Partial() after clear = %q, want empty", got)
	}
}

func TestShouldNotPersistPartialWhenStoreReadOnly(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	readOnly, err := OpenStore(root, id, StoreOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer func() { _ = readOnly.Close() }()
	if err := readOnly.SetPartial("text"); err != nil {
		t.Fatalf("SetPartial() on read-only error = %v", err)
	}
	if got := readOnly.Partial(); got != "" {
		t.Fatalf("Partial() after read-only SetPartial = %q, want empty", got)
	}
}

func TestShouldThrottlePartialWritesUntilWindowPasses(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	clock := func() time.Time { return now }
	store, err := CreateStore(root, "/work/proj", StoreOptions{Clock: clock, Rand: testOptions().Rand, NoFsync: true})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.SetPartial("a"); err != nil {
		t.Fatalf("SetPartial(a) error = %v", err)
	}
	if err := store.SetPartial("ab"); err != nil {
		t.Fatalf("SetPartial(ab) error = %v", err)
	}
	// The frozen clock keeps the first committed value; memory already shows
	// the newest text.
	if got := store.Partial(); got != "ab" {
		t.Fatalf("Partial() in memory = %q, want ab", got)
	}
	if got := store.readPartial(); got != "a" {
		t.Fatalf("persisted partial = %q, want a throttled", got)
	}
}

// gatedStorage blocks one armed Commit until release closes, so a test can
// hold a batch in flight while a later commit callback runs.
type gatedStorage struct {
	Storage
	armed   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

func (g *gatedStorage) Commit(ctx context.Context, batches [][]StorageWrite, receive func(int, Seq)) (CommitResult, error) {
	if g.armed.CompareAndSwap(true, false) {
		close(g.entered)
		<-g.release
	}
	return g.Storage.Commit(ctx, batches, receive)
}

func TestShouldKeepEveryReadModifyWriteWhenCommitsOverlap(t *testing.T) {
	base, err := openTestJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	gate := &gatedStorage{Storage: base, entered: make(chan struct{}), release: make(chan struct{})}
	session := NewSession(gate, SessionOptions{})
	t.Cleanup(func() { _ = session.Close(context.Background()) })
	ctx := context.Background()
	counter := &DocDefinition{
		Kind:    "counter",
		Version: 1,
		Scope:   "session",
		Initial: func(any) (JSONObject, error) { return JSONObject{"n": json.Number("0")}, nil },
	}
	if err := session.Commit(ctx, func(tx *Tx) error {
		_, err := tx.CreateRootConversation()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	secondEntered := make(chan struct{}, 1)
	increment := func(signal chan struct{}) error {
		return session.Commit(ctx, func(tx *Tx) error {
			doc, err := tx.SessionDoc(counter, "", nil)
			if err != nil {
				return err
			}
			if signal != nil {
				select {
				case signal <- struct{}{}:
				default:
				}
			}
			n, _ := doc.Value["n"].(json.Number).Int64()
			doc.Value["n"] = json.Number(strconv.FormatInt(n+1, 10))
			return nil
		})
	}
	gate.armed.Store(true)
	first := make(chan error, 1)
	go func() { first <- increment(nil) }()
	select {
	case <-gate.entered:
	case <-time.After(time.Second):
		t.Fatal("first commit never reached storage")
	}
	second := make(chan error, 1)
	go func() { second <- increment(secondEntered) }()
	select {
	case <-secondEntered:
		t.Fatal("second callback ran while the first commit was still in storage: the line must wait for publication")
	case <-time.After(100 * time.Millisecond):
	}
	close(gate.release)
	if err := <-first; err != nil {
		t.Fatalf("first commit error = %v", err)
	}
	if err := <-second; err != nil {
		t.Fatalf("second commit error = %v", err)
	}
	value, err := session.Snapshot(ctx, counter, DocAddress{Kind: "counter", Scope: DocumentScope{Kind: "session"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := value["n"]; got != json.Number("2") {
		t.Fatalf("counter = %v, want 2 (both read-modify-write commits saw the previous write)", got)
	}
}

func TestShouldRejectCommitAfterCloseWithErrClosed(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendMessage(ptrMessage(userMessage("late")), &MessageMeta{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("AppendMessage() after close error = %v, want ErrClosed", err)
	}
}

func TestShouldReportSessionFailedWhenStorageFailsMidCommit(t *testing.T) {
	ctx := context.Background()
	storage, err := openTestJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})
	session := NewSession(storage, SessionOptions{})
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	err = session.Commit(ctx, func(tx *Tx) error {
		_, appendErr := tx.AppendEntry(RootConversationID, &EntryDraft{Kind: "message"})
		return appendErr
	})
	if !errors.Is(err, ErrClosed) {
		t.Fatalf("Commit() after close error = %v, want ErrClosed", err)
	}
}
