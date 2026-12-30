package sessions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"unicode/utf8"
)

const (
	jsonlFormatVersion = 1
	reclaimSuffix      = ".reclaim"
)

// JSONLOptions controls the append-only JSONL storage backend.
type JSONLOptions struct {
	// Fsync flushes the log file and its directory on every commit.
	Fsync bool
	// ReadOnly opens an existing file without writing or repairing it.
	ReadOnly bool
}

// JSONLStorage is the portable append-only implementation of Storage over one
// JSONL file: one line per commit, rewritten only when a prune drops entries.
type JSONLStorage struct {
	path     string
	fsync    bool
	readOnly bool

	mu       spinLock
	memory   *MemoryStorage
	closed   bool
	poisoned error
}

type commitLine struct {
	Format int          `json:"format"`
	Type   string       `json:"type"`
	Seq    Seq          `json:"seq"`
	Writes []jsonlWrite `json:"writes"`
}

type jsonlWrite struct {
	Type    StorageWriteType `json:"type"`
	Value   json.RawMessage  `json:"value,omitempty"`
	ID      *uint64          `json:"id,omitempty"`
	Record  *DocumentCreate  `json:"record,omitempty"`
	Content *DocumentContent `json:"content,omitempty"`
}

// OpenJSONL opens or creates one JSONL storage file.
func OpenJSONL(path string, options JSONLOptions) (*JSONLStorage, error) {
	dir := filepath.Dir(path)
	if !options.ReadOnly {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, newError(msgCreateStorageDir, err)
		}
		if err := appendBytes(path, nil); err != nil {
			return nil, newError(msgCreateMainLog, err)
		}
		if options.Fsync {
			if err := flushFile(path); err != nil {
				return nil, err
			}
			if err := syncDirectory(dir); err != nil {
				return nil, err
			}
			_ = syncDirectory(filepath.Dir(dir))
		}
	}
	attempts := 1
	if options.ReadOnly {
		attempts = 5
	}
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		storage := &JSONLStorage{
			path:     path,
			fsync:    options.Fsync,
			readOnly: options.ReadOnly,
			memory:   NewMemoryStorage(),
		}
		before := fileSize(storage.path)
		err := storage.recover()
		if err == nil {
			storageLog.Infof("open jsonl file=%s fsync=%t read_only=%t attempt=%d", path, options.Fsync, options.ReadOnly, attempt)
			return storage, nil
		}
		lastErr = err
		if !options.ReadOnly || attempt == attempts || !errors.Is(err, ErrCorrupt) || fileSize(storage.path) == before {
			return nil, err
		}
	}
	return nil, lastErr
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

type parsedLine[T any] struct {
	value T
	start int
}

func readJSONLLines[T any](path string, parse func(text string, line int) (T, error)) (out []parsedLine[T], size int64, exists bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, false, nil
		}
		return nil, 0, false, newError(msgReadStorageFile, filepath.Base(path), err)
	}
	var lines []parsedLine[T]
	offset := 0
	lineNumber := 0
	for offset < len(data) {
		newline := bytes.IndexByte(data[offset:], '\n')
		if newline < 0 {
			break
		}
		lineNumber++
		lineBytes := data[offset : offset+newline]
		if !utf8.Valid(lineBytes) {
			return nil, 0, true, newError(msgInvalidUTF8, ErrCorrupt, filepath.Base(path), lineNumber)
		}
		value, err := parse(string(lineBytes), lineNumber)
		if err != nil {
			return nil, 0, true, newError(msgCorruptCause, ErrCorrupt, err)
		}
		lines = append(lines, parsedLine[T]{value: value, start: offset})
		offset += newline + 1
	}
	return lines, int64(offset), true, nil
}

func parseCommitLine(text string, line int) (commitLine, error) {
	var marker commitLine
	if err := json.Unmarshal([]byte(text), &marker); err != nil {
		return commitLine{}, newError(msgMalformedCommit, line, err)
	}
	if marker.Format != jsonlFormatVersion || marker.Type != "commit" || marker.Seq == 0 {
		return commitLine{}, newError(msgInvalidCommitMarker, line)
	}
	return marker, nil
}

func encodeWrites(writes []StorageWrite) ([]jsonlWrite, error) {
	ops := make([]jsonlWrite, 0, len(writes))
	for _, write := range writes {
		switch write.Type {
		case WriteConversation:
			data, err := json.Marshal(write.Conversation)
			if err != nil {
				return nil, err
			}
			ops = append(ops, jsonlWrite{Type: write.Type, Value: data})
		case WriteEntry:
			data, err := json.Marshal(write.Entry)
			if err != nil {
				return nil, err
			}
			ops = append(ops, jsonlWrite{Type: write.Type, Value: data})
		case WriteSubmission:
			data, err := json.Marshal(write.Submission)
			if err != nil {
				return nil, err
			}
			ops = append(ops, jsonlWrite{Type: write.Type, Value: data})
		case WriteTask:
			data, err := json.Marshal(write.Task)
			if err != nil {
				return nil, err
			}
			ops = append(ops, jsonlWrite{Type: write.Type, Value: data})
		case WriteDocumentCreate:
			ops = append(ops, jsonlWrite{Type: write.Type, Record: write.Record, Content: write.Content})
		case WriteDocumentChange:
			id := uint64(write.ID)
			ops = append(ops, jsonlWrite{Type: write.Type, ID: &id, Content: write.Content})
		case WriteDocumentRetire:
			id := uint64(write.ID)
			ops = append(ops, jsonlWrite{Type: write.Type, ID: &id})
		case WriteDocumentCopy:
			return nil, newError(msgUnresolvedDocumentCopy)
		default:
			return nil, newError(msgUnknownWriteType, write.Type)
		}
	}
	return ops, nil
}

func decodeWrites(ops []jsonlWrite) ([]StorageWrite, error) {
	writes := make([]StorageWrite, 0, len(ops))
	for _, op := range ops {
		switch op.Type {
		case WriteConversation:
			var value ConversationRecord
			if len(op.Value) == 0 || json.Unmarshal(op.Value, &value) != nil {
				return nil, newError(msgInvalidConversation, op.Type)
			}
			writes = append(writes, StorageWrite{Type: op.Type, Conversation: &value})
		case WriteEntry:
			var value EntryRecord
			if len(op.Value) == 0 || json.Unmarshal(op.Value, &value) != nil {
				return nil, newError(msgInvalidEntryDecode, op.Type)
			}
			writes = append(writes, StorageWrite{Type: op.Type, Entry: &value})
		case WriteSubmission:
			var value SubmissionRecord
			if len(op.Value) == 0 || json.Unmarshal(op.Value, &value) != nil {
				return nil, newError(msgInvalidSubmission, op.Type)
			}
			writes = append(writes, StorageWrite{Type: op.Type, Submission: &value})
		case WriteTask:
			var value TaskRecord
			if len(op.Value) == 0 || json.Unmarshal(op.Value, &value) != nil {
				return nil, newError(msgInvalidTask, op.Type)
			}
			writes = append(writes, StorageWrite{Type: op.Type, Task: &value})
		case WriteDocumentCreate:
			if op.Record == nil || op.Content == nil {
				return nil, newError(msgDocumentCreateMissing)
			}
			writes = append(writes, StorageWrite{Type: op.Type, Record: op.Record, Content: op.Content})
		case WriteDocumentChange:
			if op.ID == nil || op.Content == nil {
				return nil, newError(msgDocChangeMissingContent)
			}
			writes = append(writes, StorageWrite{Type: op.Type, ID: DocumentID(*op.ID), Content: op.Content})
		case WriteDocumentRetire:
			if op.ID == nil {
				return nil, newError(msgDocumentRetireMissingID)
			}
			writes = append(writes, StorageWrite{Type: op.Type, ID: DocumentID(*op.ID)})
		default:
			return nil, newError(msgUnknownMainOperation, op.Type)
		}
	}
	return writes, nil
}

func (s *JSONLStorage) recover() error {
	lines, complete, exists, err := readJSONLLines(s.path, parseCommitLine)
	if err != nil {
		return err
	}
	if exists && !s.readOnly && complete < fileSize(s.path) {
		if err := os.Truncate(s.path, complete); err != nil {
			return newError(msgTruncateTornCommit, err)
		}
	}
	previousSeq := Seq(0)
	for _, line := range lines {
		if line.value.Seq <= previousSeq {
			return newError(msgCommitSequenceIncrease, ErrCorrupt)
		}
		previousSeq = line.value.Seq
	}
	for _, line := range lines {
		writes, err := decodeWrites(line.value.Writes)
		if err != nil {
			return newError(msgInvalidWriteInCommit, line.value.Seq, err)
		}
		prepared, err := s.memory.PrepareCommit(writes, line.value.Seq)
		if err != nil {
			return newError(msgInvalidCommittedState, ErrCorrupt, line.value.Seq, err)
		}
		prepared.Apply()
	}
	return nil
}

func flushFile(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return newError(msgOpenForFlush, filepath.Base(path), err)
	}
	defer func() { _ = file.Close() }()
	if err := file.Sync(); err != nil {
		return newError(msgFlushFile, filepath.Base(path), err)
	}
	return nil
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return newError(msgOpenDirectoryFlush, err)
	}
	defer func() { _ = dir.Close() }()
	if err := dir.Sync(); err != nil {
		return newError(msgFlushDirectory, err)
	}
	return nil
}

func (s *JSONLStorage) assertOpen() error {
	if s.closed {
		return ErrClosed
	}
	if s.poisoned != nil {
		return newError(msgPoisonedCause, ErrPoisoned, s.poisoned)
	}
	return nil
}

func (s *JSONLStorage) readable() error {
	if s.closed {
		return ErrClosed
	}
	if s.poisoned != nil {
		return newError(msgPoisonedCause, ErrPoisoned, s.poisoned)
	}
	return nil
}

// Commit appends one line per stored batch in a single write.
func (s *JSONLStorage) Commit(ctx context.Context, batches [][]StorageWrite, receive func(int, Seq)) (CommitResult, error) {
	if s.readOnly {
		return CommitResult{}, ErrReadOnly
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.assertOpen(); err != nil {
		return CommitResult{}, err
	}
	if len(batches) == 0 {
		return CommitResult{}, nil
	}
	var content []byte
	var seqs []Seq
	var refused error
	for _, writes := range batches {
		if err := ctx.Err(); err != nil {
			return CommitResult{}, err
		}
		prepared, err := s.memory.PrepareCommit(writes, Seq(s.memory.nextSeq))
		if err != nil {
			refused = err
			break
		}
		ops, err := encodeWrites(prepared.writes)
		if err != nil {
			return CommitResult{}, err
		}
		line, err := json.Marshal(commitLine{Format: jsonlFormatVersion, Type: "commit", Seq: prepared.seq, Writes: ops})
		if err != nil {
			return CommitResult{}, err
		}
		content = append(content, line...)
		content = append(content, '\n')
		seqs = append(seqs, prepared.seq)
		// Apply each batch before preparing the next so sequence numbers and
		// validation observe the state the earlier batches leave.
		prepared.Apply()
	}
	if len(seqs) == 0 {
		return CommitResult{Refused: refused}, nil
	}
	if err := appendBytes(s.path, content); err != nil {
		s.poisoned = newError(msgAppendToFile, filepath.Base(s.path), err)
		return CommitResult{}, newError(msgPoisonedCause, ErrPoisoned, s.poisoned)
	}
	if s.fsync {
		if err := flushFile(s.path); err != nil {
			s.poisoned = err
			return CommitResult{}, newError(msgPoisonedCause, ErrPoisoned, err)
		}
		if err := syncDirectory(filepath.Dir(s.path)); err != nil {
			s.poisoned = err
			return CommitResult{}, newError(msgPoisonedCause, ErrPoisoned, err)
		}
	}
	for index := range seqs {
		receive(index, seqs[index])
	}
	return CommitResult{Stored: len(seqs), Refused: refused}, nil
}

func appendBytes(path string, content []byte) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if len(content) > 0 {
		if _, err := file.Write(content); err != nil {
			_ = file.Close()
			return err
		}
	}
	return file.Close()
}

func (s *JSONLStorage) MintID(context.Context) (ID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.readable(); err != nil {
		return 0, err
	}
	return s.memory.MintID(context.Background())
}

func (s *JSONLStorage) Conversation(ctx context.Context, id ConversationID) (*ConversationRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return nil, err
	}
	return s.memory.Conversation(ctx, id)
}

func (s *JSONLStorage) ScanConversations(ctx context.Context, query ConversationQuery, limit int, cursor *Cursor) (Page[ConversationRecord], error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return Page[ConversationRecord]{}, err
	}
	return s.memory.ScanConversations(ctx, query, limit, cursor)
}

func (s *JSONLStorage) Entry(ctx context.Context, id EntryID) (*StoredEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return nil, err
	}
	return s.memory.Entry(ctx, id)
}

func (s *JSONLStorage) VisibleEntry(ctx context.Context, conversationID ConversationID, id EntryID) (*StoredEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return nil, err
	}
	return s.memory.VisibleEntry(ctx, conversationID, id)
}

func (s *JSONLStorage) FindLatestHeadMarker(ctx context.Context, conversationID ConversationID, atOrBefore *EntryID) (*EntryRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return nil, err
	}
	return s.memory.FindLatestHeadMarker(ctx, conversationID, atOrBefore)
}

func (s *JSONLStorage) ScanEntries(ctx context.Context, query EntryQuery, limit int, cursor *Cursor) (Page[EntryRecord], error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return Page[EntryRecord]{}, err
	}
	return s.memory.ScanEntries(ctx, query, limit, cursor)
}

func (s *JSONLStorage) Task(ctx context.Context, id TaskID) (*TaskRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return nil, err
	}
	return s.memory.Task(ctx, id)
}

func (s *JSONLStorage) ScanTasks(ctx context.Context, query TaskQuery, limit int, cursor *Cursor) (Page[TaskRecord], error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return Page[TaskRecord]{}, err
	}
	return s.memory.ScanTasks(ctx, query, limit, cursor)
}

func (s *JSONLStorage) Submission(ctx context.Context, id SubmissionID) (*SubmissionRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return nil, err
	}
	return s.memory.Submission(ctx, id)
}

func (s *JSONLStorage) ScanSubmissions(ctx context.Context, query SubmissionQuery, limit int, cursor *Cursor) (Page[SubmissionRecord], error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return Page[SubmissionRecord]{}, err
	}
	return s.memory.ScanSubmissions(ctx, query, limit, cursor)
}

func (s *JSONLStorage) SubmissionByRequest(ctx context.Context, conversationID ConversationID, requestID string) (*SubmissionRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return nil, err
	}
	return s.memory.SubmissionByRequest(ctx, conversationID, requestID)
}

func (s *JSONLStorage) FindDocument(ctx context.Context, address DocumentAddress, at DocumentPoint) (*DocumentRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return nil, err
	}
	return s.memory.FindDocument(ctx, address, at)
}

func (s *JSONLStorage) Document(ctx context.Context, id DocumentID, at DocumentPoint) (*StoredDocument, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return nil, err
	}
	return s.memory.Document(ctx, id, at)
}

func (s *JSONLStorage) ScanDocuments(ctx context.Context, query DocumentQuery, limit int, cursor *Cursor) (Page[DocumentRecord], error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.readable(); err != nil {
		return Page[DocumentRecord]{}, err
	}
	return s.memory.ScanDocuments(ctx, query, limit, cursor)
}

func (s *JSONLStorage) Close(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	err := s.memory.Close(context.Background())
	storageLog.Infof("close jsonl file=%s err=%v", s.path, err)
	return err
}

// PruneCompacted rewrites the log to the checkpoint marker and the entries it
// kept, then folds only the surviving commits into a fresh memory state. Each
// surviving line keeps its original sequence.
// The log remains authoritative: a failed rewrite leaves the log untouched
// and poisons this storage instance so it must be reopened.
func (s *JSONLStorage) PruneCompacted(marker EntryID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pruneCompactedLocked(marker)
}

func (s *JSONLStorage) pruneCompactedLocked(marker EntryID) error {
	if err := s.readable(); err != nil {
		return err
	}
	entry, err := s.memory.Entry(context.Background(), marker)
	if s.readOnly {
		return ErrReadOnly
	}
	if err != nil || entry == nil || entry.Entry.Kind != compactionKind {
		return ErrEntryNotFound
	}
	head := *entry.Entry.Head
	lines, _, _, err := readJSONLLines(s.path, parseCommitLine)
	if err != nil {
		return err
	}
	var ordered []commitLine
	for _, line := range lines {
		if line.value.Seq > entry.CommitSeq {
			ordered = append(ordered, line.value)
			continue
		}
		ops, err := pruneCommitWrites(line.value.Writes, marker, head)
		if err != nil {
			return err
		}
		if len(ops) > 0 {
			ordered = append(ordered, commitLine{Format: jsonlFormatVersion, Type: "commit", Seq: line.value.Seq, Writes: ops})
		}
	}
	var kept []byte
	for _, line := range ordered {
		encoded, err := json.Marshal(line)
		if err != nil {
			return err
		}
		kept = append(kept, encoded...)
		kept = append(kept, '\n')
	}
	if err := replaceFileWithContent(filepath.Dir(s.path), filepath.Base(s.path), kept, s.fsync); err != nil {
		s.poisoned = newError(msgPruneRewriteFailed, ErrPoisoned, err)
		return s.poisoned
	}
	s.memory = NewMemoryStorage()
	return s.recover()
}

func pruneCommitWrites(ops []jsonlWrite, marker, head EntryID) ([]jsonlWrite, error) {
	kept := make([]jsonlWrite, 0, len(ops))
	for _, op := range ops {
		if op.Type != WriteEntry || len(op.Value) == 0 {
			kept = append(kept, op)
			continue
		}
		var record EntryRecord
		if err := json.Unmarshal(op.Value, &record); err != nil {
			return nil, newError(msgInvalidEntry, ErrCorrupt, err)
		}
		if record.Kind == compactionKind {
			if record.ID == marker {
				kept = append(kept, op)
			}
			continue
		}
		if record.ID >= head && record.ID < marker {
			kept = append(kept, op)
		}
	}
	return kept, nil
}

func replaceFileWithContent(dir, name string, content []byte, fsync bool) error {
	temp := filepath.Join(dir, name+reclaimSuffix)
	if err := os.WriteFile(temp, content, 0o600); err != nil {
		return err
	}
	if fsync {
		if err := flushFile(temp); err != nil {
			_ = os.Remove(temp)
			return err
		}
	}
	if err := os.Rename(temp, filepath.Join(dir, name)); err != nil {
		_ = os.Remove(temp)
		return err
	}
	if fsync {
		return syncDirectory(dir)
	}
	return nil
}
