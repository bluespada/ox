package sessions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/schema/transport"
)

type fixedRand struct{ bytes []byte }

func (r fixedRand) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = r.bytes[i%len(r.bytes)]
	}
	return len(p), nil
}

func testOptions() StoreOptions {
	seed := make([]byte, 64)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	return StoreOptions{
		Clock: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
		Rand:  bytes.NewReader(seed),
	}
}

func userMessage(text string) transport.Message {
	return transport.Message{Role: transport.RoleUser, Text: text}
}

func assistantMessage(text string) transport.Message {
	return transport.Message{Role: transport.RoleAssistant, Text: text}
}

func commitWrites(t *testing.T, storage Storage, writes ...StorageWrite) Seq {
	t.Helper()
	var seq Seq
	result, err := storage.Commit(context.Background(), [][]StorageWrite{writes}, func(_ int, committed Seq) { seq = committed })
	if err != nil {
		t.Fatalf("Commit() error = %v", err)
	}
	if result.Refused != nil {
		t.Fatalf("Commit() refused = %v", result.Refused)
	}
	return seq
}

func TestMemoryStorageConformance(t *testing.T) {
	ctx := context.Background()
	storage := NewMemoryStorage()
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})

	conversation, err := storage.Conversation(ctx, RootConversationID)
	if err != nil || conversation == nil || conversation.ID != RootConversationID {
		t.Fatalf("Conversation() = %+v, %v", conversation, err)
	}
	if result, err := storage.Commit(ctx, [][]StorageWrite{{StorageWrite{Type: WriteConversation, Conversation: &ConversationRecord{ID: RootConversationID}}}}, func(int, Seq) {}); err != nil || result.Refused == nil {
		t.Fatalf("duplicate conversation commit = %+v, %v, want refusal", result, err)
	}

	firstID, _ := storage.MintID(ctx)
	first := EntryRecord{ID: EntryID(firstID), ConversationID: RootConversationID, Kind: "message", Model: []transport.Message{userMessage("one")}}
	secondID, _ := storage.MintID(ctx)
	second := EntryRecord{ID: EntryID(secondID), ConversationID: RootConversationID, Kind: "message", Model: []transport.Message{assistantMessage("two")}}
	commitWrites(t, storage, StorageWrite{Type: WriteEntry, Entry: &first}, StorageWrite{Type: WriteEntry, Entry: &second})

	page, err := storage.ScanEntries(ctx, EntryQuery{ConversationID: RootConversationID, Order: Ascending}, 10, nil)
	if err != nil || len(page.Items) != 2 || page.Items[0].ID != first.ID || page.Items[1].ID != second.ID {
		t.Fatalf("ScanEntries() = %+v, %v", page.Items, err)
	}

	// A head marker starts the active context at itself.
	headID, _ := storage.MintID(ctx)
	head := EntryID(headID)
	marker := EntryRecord{ID: head, ConversationID: RootConversationID, Kind: "compaction", Head: &head}
	commitWrites(t, storage, StorageWrite{Type: WriteEntry, Entry: &marker})
	found, err := storage.FindLatestHeadMarker(ctx, RootConversationID, nil)
	if err != nil || found == nil || found.ID != head || found.Head == nil || *found.Head != head {
		t.Fatalf("FindLatestHeadMarker() = %+v, %v", found, err)
	}

	// A fork inherits entries through its fork point only.
	forkID, _ := storage.MintID(ctx)
	fork := ConversationRecord{ID: ConversationID(forkID), Parent: &ConversationParent{ConversationID: RootConversationID, At: first.ID}}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &fork})
	forkEntries, err := storage.ScanEntries(ctx, EntryQuery{ConversationID: fork.ID, Order: Ascending}, 10, nil)
	if err != nil || len(forkEntries.Items) != 1 || forkEntries.Items[0].ID != first.ID {
		t.Fatalf("fork entries = %+v, %v", forkEntries.Items, err)
	}
	visible, _ := storage.VisibleEntry(ctx, fork.ID, second.ID)
	if visible != nil {
		t.Fatalf("VisibleEntry(second) through fork = %+v, want nil", visible)
	}
}

func TestMemoryDocuments(t *testing.T) {
	ctx := context.Background()
	storage := NewMemoryStorage()
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})

	docID, _ := storage.MintID(ctx)
	record := DocumentCreate{
		ID:      DocumentID(docID),
		Kind:    "example",
		Scope:   DocumentScope{Kind: "conversation", ConversationID: ptrID(RootConversationID)},
		History: "rewindable",
		Fork:    "asOf",
	}
	base := DocumentContent{Version: 1, Kind: "base", Value: JSONObject{"a": json.Number("1"), "b": JSONObject{"c": json.Number("2")}}}
	createSeq := commitWrites(t, storage, StorageWrite{Type: WriteDocumentCreate, Record: &record, Content: &base})

	stored, err := storage.Document(ctx, record.ID, CurrentDocumentPoint())
	if err != nil || stored == nil || stored.Value["a"] != json.Number("1") {
		t.Fatalf("Document() = %+v, %v", stored, err)
	}
	delta := DocumentContent{Version: 1, Kind: "delta", Ops: []Op{{"s", []any{"a"}, json.Number("2")}}}
	commitWrites(t, storage, StorageWrite{Type: WriteDocumentChange, ID: record.ID, Content: &delta})

	stored, _ = storage.Document(ctx, record.ID, CurrentDocumentPoint())
	if stored.Value["a"] != json.Number("2") || stored.DeltasSinceBase != 1 {
		t.Fatalf("Document() after delta = %+v", stored)
	}
	historical, err := storage.Document(ctx, record.ID, DocumentPointAt(createSeq))
	if err != nil || historical == nil || historical.Value["a"] != json.Number("1") {
		t.Fatalf("Document() at create = %+v, %v", historical, err)
	}

	forkID, _ := storage.MintID(ctx)
	fork := ConversationRecord{ID: ConversationID(forkID), Parent: &ConversationParent{ConversationID: RootConversationID, At: 1}}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &fork})
	copyID, _ := storage.MintID(ctx)
	copyRecord := DocumentCreate{
		ID:      DocumentID(copyID),
		Kind:    "example",
		Scope:   DocumentScope{Kind: "conversation", ConversationID: ptrID(fork.ID)},
		History: "rewindable",
		Fork:    "asOf",
	}
	commitWrites(t, storage, StorageWrite{
		Type:   WriteDocumentCopy,
		Record: &copyRecord,
		Source: &DocumentCopySource{ID: record.ID, At: DocumentPointAt(createSeq)},
	})
	copied, err := storage.Document(ctx, copyRecord.ID, CurrentDocumentPoint())
	if err != nil || copied == nil || copied.Value["a"] != json.Number("1") {
		t.Fatalf("fork-copied document = %+v, %v", copied, err)
	}
}

func ptrID(id ConversationID) *ConversationID { return &id }

func TestMemoryTasksAndSubmissions(t *testing.T) {
	ctx := context.Background()
	storage := NewMemoryStorage()
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})
	taskID, _ := storage.MintID(ctx)
	input := json.RawMessage(`{"prompt":"hi"}`)
	task := TaskRecord{
		ID:             TaskID(taskID),
		ConversationID: RootConversationID,
		Kind:           "example",
		Version:        1,
		Input:          input,
		State:          TaskState{Status: TaskPending, Checkpoint: json.RawMessage(`{}`)},
	}
	commitWrites(t, storage, StorageWrite{Type: WriteTask, Task: &task})
	got, err := storage.Task(ctx, task.ID)
	if err != nil || got == nil || got.State.Status != TaskPending {
		t.Fatalf("Task() = %+v, %v", got, err)
	}
	submissionID, _ := storage.MintID(ctx)
	submission := SubmissionRecord{ID: SubmissionID(submissionID), ConversationID: RootConversationID, Type: "input", Status: "queued", RequestID: "req-1"}
	commitWrites(t, storage, StorageWrite{Type: WriteSubmission, Submission: &submission})
	byRequest, err := storage.SubmissionByRequest(ctx, RootConversationID, "req-1")
	if err != nil || byRequest == nil || byRequest.ID != submission.ID {
		t.Fatalf("SubmissionByRequest() = %+v, %v", byRequest, err)
	}
}

func TestDeltaOps(t *testing.T) {
	value := any(JSONObject{"a": json.Number("1"), "b": JSONObject{"c": json.Number("2")}, "list": []any{json.Number("1"), json.Number("2")}})
	ops := []Op{
		{"s", []any{"a"}, "3"},
		{"d", []any{"b", "c"}},
		{"p", []any{"list"}, json.Number("1"), json.Number("1"), []any{json.Number("9")}},
		{"a", []any{"a"}, "x"},
		{"t", []any{"a"}, json.Number("1")},
	}
	got, err := applyOps(value, ops)
	if err != nil {
		t.Fatalf("applyOps() error = %v", err)
	}
	object := got.(JSONObject)
	if object["a"] != "x" {
		t.Fatalf("a = %#v, want x", object["a"])
	}
	if _, exists := object["b"].(JSONObject)["c"]; exists {
		t.Fatal("b.c was not deleted")
	}
	list := object["list"].([]any)
	if len(list) != 2 || list[1] != json.Number("9") {
		t.Fatalf("list = %#v", list)
	}
	diff := diffJSONOps(JSONObject{"a": json.Number("1")}, JSONObject{"a": json.Number("2"), "b": "new"})
	if len(diff) != 2 {
		t.Fatalf("diff = %#v, want 2 ops", diff)
	}
}

func TestStoreBasics(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	first, err := store.AppendMessage(ptrMessage(userMessage("one")), MessageMeta{})
	if err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	if _, err := store.AppendMessage(ptrMessage(assistantMessage("two")), MessageMeta{Model: "m"}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	want := []transport.Message{userMessage("one"), assistantMessage("two")}
	if got := store.Transcript(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Transcript() = %+v, want %+v", got, want)
	}
	id := store.ID()
	path := store.Path()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("main.jsonl missing: %v", err)
	}
	// A read-only open can inspect a session while the writer still holds its lock.
	reader, err := OpenStore(root, id, StoreOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenStore(read-only) error = %v", err)
	}
	if got := reader.Transcript(); !reflect.DeepEqual(got, want) {
		t.Fatalf("read-only Transcript() = %+v, want %+v", got, want)
	}
	_ = reader.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	reopened, err := OpenStore(root, id, testOptions())
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if got := reopened.Transcript(); !reflect.DeepEqual(got, want) {
		t.Fatalf("reopened Transcript() = %+v, want %+v", got, want)
	}
	if got := reopened.LeafID(); got != "4" {
		t.Fatalf("LeafID() = %q, want 4", got)
	}
	if first.ID != "3" {
		t.Fatalf("first ID = %q, want 3", first.ID)
	}
	summaries, err := List(root)
	if err != nil || len(summaries) != 1 || summaries[0].ID != id || summaries[0].Entries != 2 {
		t.Fatalf("List() = %+v, %v", summaries, err)
	}
}

func ptrMessage(message transport.Message) *transport.Message { return &message }

func TestStoreStageCommitDiscard(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.StageMessage(ptrMessage(userMessage("one")), MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	if got := len(store.Entries()); got != 0 {
		t.Fatalf("entries before commit = %d, want 0", got)
	}
	if err := store.CommitTurn(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.StageMessage(ptrMessage(assistantMessage("two")), MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	if err := store.DiscardTurn(); err != nil {
		t.Fatal(err)
	}
	if got := len(store.Transcript()); got != 1 {
		t.Fatalf("transcript after discard = %d, want 1", got)
	}
}

func TestStoreRewindAndFork(t *testing.T) {
	root := t.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	for _, text := range []string{"one", "two", "three", "four"} {
		message := userMessage(text)
		if text == "two" || text == "four" {
			message = assistantMessage(text)
		}
		if _, err := store.AppendMessage(ptrMessage(message), MessageMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	entries := store.Entries()
	if err := store.Rewind(entries[1].ID); err != nil {
		t.Fatalf("Rewind() error = %v", err)
	}
	want := []transport.Message{userMessage("one"), assistantMessage("two")}
	if got := store.Transcript(); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript after rewind = %+v, want %+v", got, want)
	}
	if _, err := store.AppendMessage(ptrMessage(userMessage("alt")), MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	want = append(want, userMessage("alt"))
	if got := store.Transcript(); !reflect.DeepEqual(got, want) {
		t.Fatalf("transcript after branch = %+v, want %+v", got, want)
	}
	// Pending turns block fork.
	if _, err := store.StageMessage(ptrMessage(userMessage("pending")), MessageMeta{}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Fork(store.LeafID()); !errors.Is(err, ErrTurnActive) {
		t.Fatalf("Fork() with pending turn error = %v, want ErrTurnActive", err)
	}
	_ = store.DiscardTurn()
	fork, err := store.Fork(entries[1].ID)
	if err != nil {
		t.Fatalf("Fork() error = %v", err)
	}
	t.Cleanup(func() { _ = fork.Close() })
	if got := fork.Transcript(); !reflect.DeepEqual(got, want[:2]) {
		t.Fatalf("fork transcript = %+v, want two messages", got)
	}
	if fork.ParentSession() != store.Path() {
		t.Fatalf("fork parent = %q, want %q", fork.ParentSession(), store.Path())
	}
}

func TestJSONLRecovery(t *testing.T) {
	dir := t.TempDir()
	storage, err := OpenJSONL(dir, JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})
	id, _ := storage.MintID(context.Background())
	entry := EntryRecord{ID: EntryID(id), ConversationID: RootConversationID, Kind: "message", Model: []transport.Message{userMessage("hi")}}
	commitWrites(t, storage, StorageWrite{Type: WriteEntry, Entry: &entry})
	if err := storage.Close(context.Background()); err != nil {
		t.Fatal(err)
	}

	// A torn final marker is truncated on the next writable open.
	mainPath := filepath.Join(dir, mainFileName)
	file, err := os.OpenFile(mainPath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(`{"format":1,"type":"commit"`); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	reopened, err := OpenJSONL(dir, JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() after torn line error = %v", err)
	}
	defer reopened.Close(context.Background())
	stored, err := reopened.Entry(context.Background(), entry.ID)
	if err != nil || stored == nil || stored.Entry.ID != entry.ID {
		t.Fatalf("Entry() = %+v, %v", stored, err)
	}
	if data, _ := os.ReadFile(mainPath); strings.Contains(string(data), `"type":"commit"`) && strings.HasSuffix(string(data), `"commit"`) {
		t.Fatalf("torn line was not truncated: %q", data)
	}

	// Read-only open sees the confirmed prefix and does not repair the file.
	if err := reopened.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	file, _ = os.OpenFile(mainPath, os.O_WRONLY|os.O_APPEND, 0o600)
	_, _ = file.WriteString(`{"format":1`)
	_ = file.Close()
	before, _ := os.Stat(mainPath)
	readOnly, err := OpenJSONL(dir, JSONLOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenJSONL(read-only) error = %v", err)
	}
	stored, err = readOnly.Entry(context.Background(), entry.ID)
	if err != nil || stored == nil {
		t.Fatalf("read-only Entry() = %+v, %v", stored, err)
	}
	after, _ := os.Stat(mainPath)
	if before.Size() != after.Size() {
		t.Fatalf("read-only open changed main size from %d to %d", before.Size(), after.Size())
	}
	if _, err := readOnly.Commit(context.Background(), [][]StorageWrite{{StorageWrite{Type: WriteEntry, Entry: &entry}}}, func(int, Seq) {}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only Commit() error = %v, want ErrReadOnly", err)
	}
	_ = readOnly.Close(context.Background())
}

func TestJSONLMultipleBatchesAndSidecars(t *testing.T) {
	dir := t.TempDir()
	storage, err := OpenJSONL(dir, JSONLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	root := ConversationRecord{ID: RootConversationID}
	docID, _ := storage.MintID(context.Background())
	doc := DocumentCreate{ID: DocumentID(docID), Kind: "progress", Scope: DocumentScope{Kind: "session"}, History: "latest", Fork: "initial"}
	doc.History = ""
	doc.Fork = ""
	firstID, _ := storage.MintID(context.Background())
	first := EntryRecord{ID: EntryID(firstID), ConversationID: RootConversationID, Kind: "message", Model: []transport.Message{userMessage("one")}}
	secondID, _ := storage.MintID(context.Background())
	second := EntryRecord{ID: EntryID(secondID), ConversationID: RootConversationID, Kind: "message", Model: []transport.Message{assistantMessage("two")}}
	var seqs []Seq
	_, err = storage.Commit(context.Background(), [][]StorageWrite{
		{
			{Type: WriteConversation, Conversation: &root},
			{Type: WriteDocumentCreate, Record: &doc, Content: &DocumentContent{Version: 1, Kind: "base", Value: JSONObject{"n": json.Number("1")}}},
		},
		{{Type: WriteEntry, Entry: &first}},
		{{Type: WriteEntry, Entry: &second}},
	}, func(index int, seq Seq) {
		if index != len(seqs) {
			t.Fatalf("receive index = %d, want %d", index, len(seqs))
		}
		seqs = append(seqs, seq)
	})
	if err != nil {
		t.Fatalf("Commit() error = %v", err)
	}
	if len(seqs) != 3 {
		t.Fatalf("receipts = %v, want 3", seqs)
	}
	if err := storage.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenJSONL(dir, JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	defer reopened.Close(context.Background())
	got, _ := reopened.Document(context.Background(), doc.ID, CurrentDocumentPoint())
	if got == nil || got.Value["n"] != json.Number("1") {
		t.Fatalf("Document() = %+v", got)
	}
	page, err := reopened.ScanEntries(context.Background(), EntryQuery{ConversationID: RootConversationID, Order: Ascending}, 10, nil)
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("ScanEntries() = %+v, %v", page.Items, err)
	}
}

func TestLegacyJSONCMigration(t *testing.T) {
	root := t.TempDir()
	slug, _ := WorkspaceSlug("/work/proj")
	dir := filepath.Join(root, slug)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	id := "019b7ca9-8c88-7637-b839-3a3b3c3d3e40"
	name := "2026-01-02T03-04-05Z_" + id + ".jsonc"
	content := `{
  // legacy jsonc comment
  "type": "session",
  "version": 1,
  "id": "` + id + `",
  "timestamp": "2026-01-02T03:04:05Z",
  "cwd": "/work/proj",
  "entries": [
    {"id":"e1","type":"message","timestamp":"2026-01-02T03:04:05Z","message":{"role":"user","text":"hi"}}
  ],
  "snapshots": [
    {"id":"e2","parentId":"e1","type":"message","timestamp":"2026-01-02T03:04:05Z","message":{"role":"assistant","text":"hello"}}
  ]
}`
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(root, id, testOptions())
	if err != nil {
		t.Fatalf("OpenStore(legacy) error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	want := []transport.Message{userMessage("hi"), assistantMessage("hello")}
	if got := store.Transcript(); !reflect.DeepEqual(got, want) {
		t.Fatalf("migrated Transcript() = %+v, want %+v", got, want)
	}
}

func TestSessionDocumentsTasksAndSubmissions(t *testing.T) {
	ctx := context.Background()
	storage, err := OpenJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close(ctx)
	session := NewSession(storage, SessionOptions{})

	counter := &DocDefinition{
		Kind:    "counter",
		Version: 1,
		Scope:   "conversation",
		History: "rewindable",
		Fork:    "asOf",
		Initial: func(seed any) (JSONObject, error) {
			return JSONObject{"n": json.Number("0")}, nil
		},
		CheckpointWhen: func(_ JSONObject, ops []Op, info CheckpointInfo) bool {
			return info.DeltasSinceBase >= 2
		},
	}
	var conversationID ConversationID
	var entryID EntryID
	if err := session.Commit(ctx, func(tx *Tx) error {
		if _, err := tx.CreateRootConversation(); err != nil {
			return err
		}
		conversationID = RootConversationID
		entry, err := tx.AppendEntry(conversationID, EntryDraft{Kind: "message", Model: []transport.Message{userMessage("hi")}})
		if err != nil {
			return err
		}
		entryID = entry.ID
		doc, err := tx.ConversationDoc(counter, conversationID, "", nil)
		if err != nil {
			return err
		}
		doc.Value["n"] = json.Number("1")
		return nil
	}); err != nil {
		t.Fatalf("first commit error = %v", err)
	}
	value, err := session.Snapshot(ctx, counter, DocAddress{Scope: DocumentScope{Kind: "conversation", ConversationID: &conversationID}, Kind: "counter"})
	if err != nil || value["n"] != json.Number("1") {
		t.Fatalf("Snapshot() = %v, %v", value, err)
	}
	for i := 0; i < 2; i++ {
		if err := session.Commit(ctx, func(tx *Tx) error {
			doc, err := tx.ConversationDoc(counter, conversationID, "", nil)
			if err != nil {
				return err
			}
			doc.Value["n"] = json.Number(fmt.Sprint(i + 2))
			return nil
		}); err != nil {
			t.Fatalf("increment commit error = %v", err)
		}
	}
	value, err = session.Snapshot(ctx, counter, DocAddress{Scope: DocumentScope{Kind: "conversation", ConversationID: &conversationID}, Kind: "counter"})
	if err != nil || value["n"] != json.Number("3") {
		t.Fatalf("Snapshot() after deltas = %v, %v", value, err)
	}
	// As-of read at the first entry sees the first value.
	asOf, err := session.SnapshotAsOf(ctx, counter, conversationID, "", entryID)
	if err != nil || asOf["n"] != json.Number("1") {
		t.Fatalf("SnapshotAsOf() = %v, %v", asOf, err)
	}

	var taskID TaskID
	if err := session.Commit(ctx, func(tx *Tx) error {
		id, err := tx.CreateTask(TaskSpec{Kind: "work", Version: 1, Input: json.RawMessage(`{}`)}, TaskOptions{
			Ownership:      ConversationOwnership{Kind: "ownerless"},
			ConversationID: &conversationID,
		})
		if err != nil {
			return err
		}
		taskID = id
		doc, err := tx.TaskDoc(&DocDefinition{
			Kind:    "task-note",
			Version: 1,
			Scope:   "task",
			Initial: func(any) (JSONObject, error) { return JSONObject{}, nil },
		}, taskID, "", nil)
		if err != nil {
			return err
		}
		doc.Value["note"] = "live"
		submission, err := tx.CreateSubmission(SubmissionCreate{ConversationID: conversationID, Type: "input", Status: "queued", RequestID: "r1"})
		if err != nil {
			return err
		}
		return tx.PlaceSubmission(submission.ID, entryID)
	}); err != nil {
		t.Fatalf("task commit error = %v", err)
	}
	task, err := storage.Task(ctx, taskID)
	if err != nil || task == nil || task.State.Status != TaskPending {
		t.Fatalf("Task() = %+v, %v", task, err)
	}
	docAddress := DocumentAddress{Kind: "task-note", Scope: DocumentScope{Kind: "task", TaskID: &taskID}}
	record, err := storage.FindDocument(ctx, docAddress, CurrentDocumentPoint())
	if err != nil || record == nil {
		t.Fatalf("task document missing: %+v, %v", record, err)
	}
	if err := session.Commit(ctx, func(tx *Tx) error {
		current, err := tx.Task(taskID)
		if err != nil {
			return err
		}
		current.State.Status = TaskTerminal
		current.State.Outcome = json.RawMessage(`{"status":"completed","result":null}`)
		return tx.SetTask(*current)
	}); err != nil {
		t.Fatalf("terminal task commit error = %v", err)
	}
	record, err = storage.FindDocument(ctx, docAddress, CurrentDocumentPoint())
	if err != nil || record != nil {
		t.Fatalf("task document after terminal = %+v, %v, want nil", record, err)
	}
	submission, err := storage.SubmissionByRequest(ctx, conversationID, "r1")
	if err != nil || submission == nil || submission.Status != "placed" {
		t.Fatalf("submission = %+v, %v", submission, err)
	}
}

func TestForkCopiesDocuments(t *testing.T) {
	ctx := context.Background()
	storage, err := OpenJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close(ctx)
	session := NewSession(storage, SessionOptions{})
	docDefinition := &DocDefinition{
		Kind:    "forked",
		Version: 1,
		Scope:   "conversation",
		History: "rewindable",
		Fork:    "asOf",
		Initial: func(any) (JSONObject, error) { return JSONObject{"v": json.Number("0")}, nil },
	}
	var at EntryID
	var childID ConversationID
	if err := session.Commit(ctx, func(tx *Tx) error {
		if _, err := tx.CreateRootConversation(); err != nil {
			return err
		}
		entry, err := tx.AppendEntry(RootConversationID, EntryDraft{Kind: "message", Model: []transport.Message{userMessage("hi")}})
		if err != nil {
			return err
		}
		at = entry.ID
		doc, err := tx.ConversationDoc(docDefinition, RootConversationID, "", nil)
		if err != nil {
			return err
		}
		doc.Value["v"] = json.Number("1")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := session.Commit(ctx, func(tx *Tx) error {
		child, err := tx.ForkConversation(RootConversationID, at, ConversationOwnership{Kind: "ownerless"})
		if err != nil {
			return err
		}
		childID = child.ID
		doc, err := tx.ConversationDoc(docDefinition, childID, "", nil)
		if err != nil {
			return err
		}
		if doc.Value["v"] != json.Number("1") {
			t.Fatalf("forked draft value = %v, want 1", doc.Value["v"])
		}
		doc.Value["v"] = json.Number("2")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	address := DocumentAddress{Kind: "forked", Scope: DocumentScope{Kind: "conversation", ConversationID: &childID}}
	record, err := storage.FindDocument(ctx, address, CurrentDocumentPoint())
	if err != nil || record == nil {
		t.Fatalf("forked document = %+v, %v", record, err)
	}
	value, err := storage.Document(ctx, record.ID, CurrentDocumentPoint())
	if err != nil || value == nil || value.Value["v"] != json.Number("2") {
		t.Fatalf("forked value = %+v, %v", value, err)
	}
}

func TestJSONLRecoveryWithDocumentsAndTasks(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	storage, err := OpenJSONL(dir, JSONLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	root := ConversationRecord{ID: RootConversationID}
	conversationID := RootConversationID
	docID, _ := storage.MintID(ctx)
	doc := DocumentCreate{
		ID:      DocumentID(docID),
		Kind:    "rewindable",
		Scope:   DocumentScope{Kind: "conversation", ConversationID: &conversationID},
		History: "rewindable",
		Fork:    "asOf",
	}
	createSeq := commitWrites(t, storage,
		StorageWrite{Type: WriteConversation, Conversation: &root},
		StorageWrite{Type: WriteDocumentCreate, Record: &doc, Content: &DocumentContent{Version: 1, Kind: "base", Value: JSONObject{"n": json.Number("1")}}},
	)
	commitWrites(t, storage, StorageWrite{
		Type:    WriteDocumentChange,
		ID:      doc.ID,
		Content: &DocumentContent{Version: 1, Kind: "delta", Ops: []Op{{"s", []any{"n"}, json.Number("2")}}},
	})
	taskID, _ := storage.MintID(ctx)
	task := TaskRecord{ID: TaskID(taskID), ConversationID: RootConversationID, Kind: "work", Version: 1, Input: json.RawMessage(`{}`), State: TaskState{Status: TaskPending, Checkpoint: json.RawMessage(`{}`)}}
	commitWrites(t, storage, StorageWrite{Type: WriteTask, Task: &task})
	task.State.Status = TaskTerminal
	task.State.Outcome = json.RawMessage(`{"status":"completed","result":null}`)
	commitWrites(t, storage, StorageWrite{Type: WriteTask, Task: &task})
	if err := storage.Close(ctx); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenJSONL(dir, JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	defer reopened.Close(ctx)
	current, err := reopened.Document(ctx, doc.ID, CurrentDocumentPoint())
	if err != nil || current == nil || fmt.Sprint(current.Value["n"]) != "2" || current.DeltasSinceBase != 1 {
		t.Fatalf("reopened document = %+v, %v", current, err)
	}
	historical, err := reopened.Document(ctx, doc.ID, DocumentPointAt(createSeq))
	if err != nil || historical == nil || fmt.Sprint(historical.Value["n"]) != "1" {
		t.Fatalf("historical document = %+v, %v", historical, err)
	}
	reopenedTask, err := reopened.Task(ctx, task.ID)
	if err != nil || reopenedTask == nil || reopenedTask.State.Status != TaskTerminal {
		t.Fatalf("reopened task = %+v, %v", reopenedTask, err)
	}
	// Terminal task sidecars are reclaimed after commit/recovery.
	if _, err := os.Stat(filepath.Join(dir, sidecarFileName("task", uint64(task.ID)))); !os.IsNotExist(err) {
		t.Fatalf("terminal task sidecar still exists: %v", err)
	}
}

func TestObserveDocAndCommits(t *testing.T) {
	ctx := context.Background()
	storage, err := OpenJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	session := NewSession(storage, SessionOptions{})
	def := &DocDefinition{
		Kind:    "watched",
		Version: 1,
		Scope:   "session",
		Initial: func(any) (JSONObject, error) { return JSONObject{"n": json.Number("0")}, nil },
	}
	address := DocAddress{Scope: DocumentScope{Kind: "session"}, Kind: "watched"}
	var advances []DocAdvance
	observer := observerFunc(func(a DocAdvance) { advances = append(advances, a) })
	if err := session.Commit(ctx, func(tx *Tx) error {
		doc, err := tx.SessionDoc(def, "", nil)
		if err != nil {
			return err
		}
		doc.Value["n"] = json.Number("1")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	observation, err := session.ObserveDoc(ctx, def, address, observer)
	if err != nil || observation.Value["n"] != json.Number("1") {
		t.Fatalf("ObserveDoc() = %+v, %v", observation, err)
	}
	var commits []CommitPublication
	detach := session.ObserveCommits(func(publication CommitPublication) { commits = append(commits, publication) })
	if err := session.Commit(ctx, func(tx *Tx) error {
		doc, err := tx.SessionDoc(def, "", nil)
		if err != nil {
			return err
		}
		doc.Value["n"] = json.Number("2")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(advances) != 1 || advances[0].Value["n"] != json.Number("2") || advances[0].Retired {
		t.Fatalf("advances = %+v", advances)
	}
	if len(commits) != 1 || commits[0].Seq == 0 {
		t.Fatalf("commits = %+v", commits)
	}
	detach()
	observation.Detach()
	if err := session.Commit(ctx, func(tx *Tx) error {
		doc, err := tx.SessionDoc(def, "", nil)
		if err != nil {
			return err
		}
		doc.Value["n"] = json.Number("3")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(advances) != 1 {
		t.Fatalf("detached observer got %d advances", len(advances))
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

type observerFunc func(DocAdvance)

func (f observerFunc) Advance(advance DocAdvance) { f(advance) }
func (f observerFunc) End(DocEnd)                 {}

func TestSessionConcurrentCommits(t *testing.T) {
	ctx := context.Background()
	storage, err := OpenJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatal(err)
	}
	session := NewSession(storage, SessionOptions{})
	if err := session.Commit(ctx, func(tx *Tx) error {
		_, err := tx.CreateRootConversation()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	const count = 16
	errs := make(chan error, count)
	for i := 0; i < count; i++ {
		go func(n int) {
			errs <- session.Commit(ctx, func(tx *Tx) error {
				_, err := tx.AppendEntry(RootConversationID, EntryDraft{Kind: "message", Model: []transport.Message{userMessage(fmt.Sprintf("%d", n))}})
				return err
			})
		}(i)
	}
	for i := 0; i < count; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent commit error = %v", err)
		}
	}
	page, err := storage.ScanEntries(ctx, EntryQuery{ConversationID: RootConversationID, Order: Ascending}, 100, nil)
	if err != nil || len(page.Items) != count {
		t.Fatalf("entries = %d, %v, want %d", len(page.Items), err, count)
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyWorkspaceSlug(t *testing.T) {
	got, err := WorkspaceSlug("/home/user/workspace/project")
	if err != nil || got != "--home-user-workspace-project--" {
		t.Fatalf("WorkspaceSlug() = %q, %v", got, err)
	}
	if a, b := bytes.Repeat([]byte("a"), 3), bytes.Repeat([]byte("a"), 3); !bytes.Equal(a, b) {
		t.Fatal("unreachable")
	}
}
