package sessions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
)

func compactTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := CreateStore(t.TempDir(), "/work/proj", StoreOptions{
		Clock: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
		Rand:  fixedRand{bytes: []byte{1, 2, 3, 4, 5, 6, 7, 8}},
		Fsync: true,
	})
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

// A compaction checkpoint prunes superseded entries from main.jsonl and from
// the reopened in-memory state, leaving only the marker and kept tail.
func TestShouldLoadOnlyCompactedWindowAfterReopen(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, "old question"),
		compactionMessage(protocol.RoleAssistant, "old answer"),
		compactionMessage(protocol.RoleUser, "tail question"),
		compactionMessage(protocol.RoleAssistant, "tail answer"),
	)
	if _, err := store.Compact(context.Background(), 4, &fixedSummarizer{text: "## Goal\nkeep tests green"}); err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	entries := store.Entries()
	if len(entries) != 3 {
		t.Fatalf("Entries() = %d, want 2 kept messages plus compaction marker", len(entries))
	}
	if entries[0].Message == nil || entries[0].Message.Text != "tail question" ||
		entries[1].Message == nil || entries[1].Message.Text != "tail answer" {
		t.Fatalf("Entries()[:2] = %+v, want kept tail", entries[:2])
	}
	if entries[2].Type != EntryType(compactionKind) {
		t.Fatalf("Entries()[2].Type = %q, want %q", entries[2].Type, compactionKind)
	}
	root := filepath.Dir(filepath.Dir(store.Dir()))
	id := store.ID()
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	reopened, err := OpenStore(root, id, StoreOptions{})
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	got := reopened.Entries()
	if len(got) != 3 {
		t.Fatalf("reopened Entries() = %d, want 3", len(got))
	}
	if got[0].Message == nil || got[0].Message.Text != "tail question" ||
		got[1].Message == nil || got[1].Message.Text != "tail answer" ||
		got[2].Type != EntryType(compactionKind) {
		t.Fatalf("reopened Entries() = %+v, want kept tail plus compaction marker", got)
	}
	if transcript := reopened.Transcript(); len(transcript) != 3 ||
		!strings.Contains(transcript[0].Text, "## Goal") ||
		transcript[1].Text != "tail question" || transcript[2].Text != "tail answer" {
		t.Fatalf("reopened Transcript() = %+v, want summary plus kept tail", transcript)
	}
}

func TestShouldRemoveSupersededEntryBytesFromMainLog(t *testing.T) {
	store := storeWithMessages(t,
		compactionMessage(protocol.RoleUser, "SUPERSEDED_SECRET_MARKER"),
		compactionMessage(protocol.RoleAssistant, "old answer"),
		compactionMessage(protocol.RoleUser, "kept question"),
	)
	if _, err := store.Compact(context.Background(), 1, &fixedSummarizer{text: "summary"}); err != nil {
		t.Fatalf("Compact() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(store.Dir(), mainFileName))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if strings.Contains(string(data), "SUPERSEDED_SECRET_MARKER") {
		t.Fatal("main.jsonl still contains a superseded entry")
	}
	if !strings.Contains(string(data), "kept question") {
		t.Fatal("main.jsonl lost the kept tail")
	}
}

// Pruning keeps live non-entry state that old commits created.
func TestShouldPreserveDocumentsAndConversationsAcrossPrune(t *testing.T) {
	storage, err := OpenJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})
	old := mintEntry(t, storage, ptrMessage(userMessage("old")))
	kept := mintEntry(t, storage, ptrMessage(userMessage("kept")))
	marker := mintCompaction(t, storage, kept.ID)
	taskID, err := storage.MintID(context.Background())
	if err != nil {
		t.Fatalf("MintID() error = %v", err)
	}
	task := TaskRecord{ID: TaskID(taskID), State: TaskState{Status: TaskPending}}
	commitWrites(t, storage,
		StorageWrite{Type: WriteEntry, Entry: &old},
		StorageWrite{Type: WriteEntry, Entry: &kept},
		StorageWrite{Type: WriteEntry, Entry: &marker},
		StorageWrite{Type: WriteTask, Task: &task},
	)
	if err := storage.PruneCompacted(marker.ID); err != nil {
		t.Fatalf("PruneCompacted() error = %v", err)
	}
	if err := storage.Close(context.Background()); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	reopened, err := OpenJSONL(storage.dir, JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close(context.Background()) })
	if entry, err := reopened.Entry(context.Background(), old.ID); err != nil || entry != nil {
		t.Fatalf("reopened Entry(old) = %+v, %v; want nil", entry, err)
	}
	if entry, err := reopened.Entry(context.Background(), kept.ID); err != nil || entry == nil || entry.Entry.ID != kept.ID {
		t.Fatalf("reopened Entry(kept) = %+v, %v; want ID %d", entry, err, kept.ID)
	}
	if conversation, err := reopened.Conversation(context.Background(), RootConversationID); err != nil || conversation == nil {
		t.Fatalf("reopened Conversation(root) = %+v, %v; want root", conversation, err)
	}
	if stored, err := reopened.Task(context.Background(), task.ID); err != nil || stored == nil || stored.ID != task.ID {
		t.Fatalf("reopened Task(%d) = %+v, %v; want task ID %d", task.ID, stored, err, task.ID)
	}
}

// Prune rejects an unknown marker and leaves the log unchanged.
func TestShouldReturnErrEntryNotFoundWhenPruneMarkerIsNotCompaction(t *testing.T) {
	storage, err := OpenJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	t.Cleanup(func() { _ = storage.Close(context.Background()) })
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})
	message := mintEntry(t, storage, ptrMessage(userMessage("plain")))
	commitWrites(t, storage, StorageWrite{Type: WriteEntry, Entry: &message})
	if err := storage.PruneCompacted(message.ID); !errors.Is(err, ErrEntryNotFound) {
		t.Fatalf("PruneCompacted(%d) error = %v, want ErrEntryNotFound", message.ID, err)
	}
}

func TestShouldReturnErrEntryNotFoundWhenPruneMarkerMissing(t *testing.T) {
	storage, err := OpenJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	t.Cleanup(func() { _ = storage.Close(context.Background()) })
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})
	before, err := os.ReadFile(filepath.Join(storage.dir, mainFileName))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if err := storage.PruneCompacted(99); !errors.Is(err, ErrEntryNotFound) {
		t.Fatalf("PruneCompacted(99) error = %v, want ErrEntryNotFound", err)
	}
	after, err := os.ReadFile(filepath.Join(storage.dir, mainFileName))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if !bytes.Equal(after, before) {
		t.Fatal("main.jsonl changed after a refused prune")
	}
}

// Pruning preserves entries appended after the compaction marker.
func TestShouldKeepEntriesAppendedAfterCompactionMarker(t *testing.T) {
	storage, err := OpenJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	t.Cleanup(func() { _ = storage.Close(context.Background()) })
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})
	old := mintEntry(t, storage, ptrMessage(userMessage("old")))
	kept := mintEntry(t, storage, ptrMessage(userMessage("kept")))
	marker := mintCompaction(t, storage, kept.ID)
	later := mintEntry(t, storage, ptrMessage(userMessage("later")))
	commitWrites(t, storage,
		StorageWrite{Type: WriteEntry, Entry: &old},
		StorageWrite{Type: WriteEntry, Entry: &kept},
		StorageWrite{Type: WriteEntry, Entry: &marker},
	)
	commitWrites(t, storage, StorageWrite{Type: WriteEntry, Entry: &later})
	if err := storage.PruneCompacted(marker.ID); err != nil {
		t.Fatalf("PruneCompacted() error = %v", err)
	}
	if entry, err := storage.Entry(context.Background(), later.ID); err != nil || entry == nil || entry.Entry.ID != later.ID {
		t.Fatalf("Entry(later) = %+v, %v; want ID %d", entry, err, later.ID)
	}
	if entry, err := storage.Entry(context.Background(), old.ID); err != nil || entry != nil {
		t.Fatalf("Entry(old) = %+v, %v; want nil", entry, err)
	}
}

// Prune refuses read-only storage without touching disk.
func TestShouldReturnErrReadOnlyWhenPruningReadOnlyStorage(t *testing.T) {
	dir := t.TempDir()
	writable, err := OpenJSONL(dir, JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, writable, StorageWrite{Type: WriteConversation, Conversation: &root})
	marker := EntryRecord{ID: 2, ConversationID: RootConversationID, Kind: compactionKind}
	commitWrites(t, writable, StorageWrite{Type: WriteEntry, Entry: &marker})
	if err := writable.Close(context.Background()); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	readOnly, err := OpenJSONL(dir, JSONLOptions{ReadOnly: true})
	if err != nil {
		t.Fatalf("OpenJSONL(read-only) error = %v", err)
	}
	t.Cleanup(func() { _ = readOnly.Close(context.Background()) })
	if err := readOnly.PruneCompacted(marker.ID); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("PruneCompacted() error = %v, want ErrReadOnly", err)
	}
}

// A rewrite failure propagates out of Compact instead of being swallowed.
func TestShouldReportPruneFailureFromCompact(t *testing.T) {
	store := compactTestStore(t)
	for _, msg := range []protocol.Message{
		compactionMessage(protocol.RoleUser, longText(400)),
		compactionMessage(protocol.RoleAssistant, longText(400)),
		compactionMessage(protocol.RoleUser, "tail"),
	} {
		if _, err := store.AppendMessage(&msg, &MessageMeta{}); err != nil {
			t.Fatalf("AppendMessage() error = %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(store.Dir(), mainFileName+reclaimSuffix), []byte("{"), 0o200); err != nil {
		t.Fatalf("WriteFile(reclaim) error = %v", err)
	}
	_, err := store.Compact(context.Background(), 1, &fixedSummarizer{text: "summary"})
	if err == nil || !errors.Is(err, ErrPoisoned) {
		t.Fatalf("Compact() error = %v, want ErrPoisoned from prune", err)
	}
}

// A torn rewrite must not replace the durable log.
func TestShouldKeepOriginalMainLogWhenPruneRewriteFails(t *testing.T) {
	dir := t.TempDir()
	storage, err := OpenJSONL(dir, JSONLOptions{Fsync: true})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})
	old := EntryRecord{ID: 2, ConversationID: RootConversationID, Kind: "message", Model: []protocol.Message{userMessage("old")}}
	kept := EntryRecord{ID: 3, ConversationID: RootConversationID, Kind: "message", Model: []protocol.Message{userMessage("kept")}}
	marker := EntryRecord{ID: 4, ConversationID: RootConversationID, Kind: compactionKind, Head: &kept.ID}
	commitWrites(t, storage,
		StorageWrite{Type: WriteEntry, Entry: &old},
		StorageWrite{Type: WriteEntry, Entry: &kept},
		StorageWrite{Type: WriteEntry, Entry: &marker},
	)
	before, err := os.ReadFile(filepath.Join(dir, mainFileName))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, mainFileName+reclaimSuffix), []byte("{"), 0o600); err != nil {
		t.Fatalf("WriteFile(reclaim) error = %v", err)
	}
	if err := os.Chmod(filepath.Join(dir, mainFileName+reclaimSuffix), 0o200); err != nil {
		t.Fatalf("Chmod(reclaim) error = %v", err)
	}
	err = storage.PruneCompacted(marker.ID)
	if err == nil || !errors.Is(err, ErrPoisoned) {
		t.Fatalf("PruneCompacted() error = %v, want ErrPoisoned", err)
	}
	after, err := os.ReadFile(filepath.Join(dir, mainFileName))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if !bytes.Equal(after, before) {
		t.Fatal("main.jsonl was replaced despite a failed prune rewrite")
	}
	if err := storage.Close(context.Background()); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	storage.mu.Lock()
	poisoned := storage.poisoned
	storage.mu.Unlock()
	if !errors.Is(poisoned, ErrPoisoned) {
		t.Fatalf("poisoned = %v, want ErrPoisoned", poisoned)
	}
	reopened, err := OpenJSONL(dir, JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close(context.Background()) })
	if entry, err := reopened.Entry(context.Background(), old.ID); err != nil || entry == nil {
		t.Fatalf("Entry(old) after failed prune = %+v, %v; want old entry", entry, err)
	}
}

// Pruning folds only the surviving commits into a fresh memory state.
func TestShouldReplaySurvivingCommitsInOrderAfterPrune(t *testing.T) {
	storage, err := OpenJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	t.Cleanup(func() { _ = storage.Close(context.Background()) })
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})
	old := EntryRecord{ID: 2, ConversationID: RootConversationID, Kind: "message", Model: []protocol.Message{userMessage("old")}}
	commitWrites(t, storage, StorageWrite{Type: WriteEntry, Entry: &old})
	kept := EntryRecord{ID: 3, ConversationID: RootConversationID, Kind: "message", Model: []protocol.Message{userMessage("kept")}}
	commitWrites(t, storage, StorageWrite{Type: WriteEntry, Entry: &kept})
	marker := EntryRecord{ID: 4, ConversationID: RootConversationID, Kind: compactionKind, Head: &kept.ID}
	commitWrites(t, storage, StorageWrite{Type: WriteEntry, Entry: &marker})
	if err := storage.PruneCompacted(marker.ID); err != nil {
		t.Fatalf("PruneCompacted() error = %v", err)
	}
	if entry, err := storage.Entry(context.Background(), old.ID); err != nil || entry != nil {
		t.Fatalf("in-memory Entry(old) = %+v, %v; want nil", entry, err)
	}
	// The conversation (1), kept entry (3) and marker (4) keep their original seqs.
	seqs := readMainSeqs(t, filepath.Join(storage.dir, mainFileName))
	if len(seqs) != 3 || seqs[0] != 1 || seqs[1] != 3 || seqs[2] != 4 {
		t.Fatalf("surviving commit seqs = %v, want [1 3 4]", seqs)
	}
	next := EntryRecord{ID: 5, ConversationID: RootConversationID, Kind: "message", Model: []protocol.Message{userMessage("next")}}
	commitWrites(t, storage, StorageWrite{Type: WriteEntry, Entry: &next})
	if entry, err := storage.Entry(context.Background(), next.ID); err != nil || entry == nil || entry.Entry.ID != 5 {
		t.Fatalf("Entry(next) = %+v, %v; want ID 5", entry, err)
	}
}

// A live document sidecar survives a prune because its marker keeps its seq.
func TestShouldKeepDocumentSidecarAcrossPrune(t *testing.T) {
	storage, err := OpenJSONL(t.TempDir(), JSONLOptions{})
	if err != nil {
		t.Fatalf("OpenJSONL() error = %v", err)
	}
	t.Cleanup(func() { _ = storage.Close(context.Background()) })
	ctx := context.Background()
	root := ConversationRecord{ID: RootConversationID}
	commitWrites(t, storage, StorageWrite{Type: WriteConversation, Conversation: &root})
	docID, _ := storage.MintID(ctx)
	doc := DocumentCreate{
		ID:      DocumentID(docID),
		Kind:    "example",
		Scope:   DocumentScope{Kind: "conversation", ConversationID: ptrID(RootConversationID)},
		History: "rewindable",
		Fork:    "asOf",
	}
	base := DocumentContent{Version: 1, Kind: "base", Value: JSONObject{"a": json.Number("1")}}
	commitWrites(t, storage, StorageWrite{Type: WriteDocumentCreate, Record: &doc, Content: &base})
	old := mintEntry(t, storage, ptrMessage(userMessage("old")))
	kept := mintEntry(t, storage, ptrMessage(userMessage("kept")))
	marker := mintCompaction(t, storage, kept.ID)
	commitWrites(t, storage,
		StorageWrite{Type: WriteEntry, Entry: &old},
		StorageWrite{Type: WriteEntry, Entry: &kept},
		StorageWrite{Type: WriteEntry, Entry: &marker},
	)
	if err := storage.PruneCompacted(marker.ID); err != nil {
		t.Fatalf("PruneCompacted() error = %v", err)
	}
	if stored, err := storage.Document(ctx, doc.ID, CurrentDocumentPoint()); err != nil || stored == nil {
		t.Fatalf("Document() after prune = %+v, %v; want doc", stored, err)
	}
}

func mintEntry(t *testing.T, storage Storage, message *protocol.Message) EntryRecord {
	t.Helper()
	id, err := storage.MintID(context.Background())
	if err != nil {
		t.Fatalf("MintID() error = %v", err)
	}
	return EntryRecord{ID: EntryID(id), ConversationID: RootConversationID, Kind: "message", Model: []protocol.Message{*message}}
}

func mintCompaction(t *testing.T, storage Storage, head EntryID) EntryRecord {
	t.Helper()
	id, err := storage.MintID(context.Background())
	if err != nil {
		t.Fatalf("MintID() error = %v", err)
	}
	return EntryRecord{ID: EntryID(id), ConversationID: RootConversationID, Kind: compactionKind, Head: &head}
}

func readMainSeqs(t *testing.T, path string) []Seq {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	var seqs []Seq
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		var marker struct {
			Seq Seq `json:"seq"`
		}
		if err := json.Unmarshal([]byte(line), &marker); err != nil {
			t.Fatalf("Unmarshal(%q) error = %v", line, err)
		}
		seqs = append(seqs, marker.Seq)
	}
	return seqs
}
