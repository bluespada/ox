package sessions

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	jsonlFormatVersion = 1
	mainFileName       = "main.jsonl"
	reclaimSuffix      = ".reclaim"
)

// JSONLOptions controls the append-only JSONL storage backend.
type JSONLOptions struct {
	// Fsync flushes sidecars, main.jsonl and their directories on every commit.
	Fsync bool
	// ReadOnly opens an existing directory without writing or repairing it.
	ReadOnly bool
}

var sidecarFilePattern = regexp.MustCompile(`^(doc|task)-(0|[1-9]\d*)\.jsonl$`)

// JSONLStorage is the portable append-only implementation of Storage.
type JSONLStorage struct {
	dir      string
	mainPath string
	fsync    bool
	readOnly bool

	mu       spinLock
	memory   *MemoryStorage
	closed   bool
	poisoned error

	currentOnlyDocuments map[DocumentID]bool
	liveTaskSidecars     map[TaskID]bool
}

type parsedLine[T any] struct {
	value T
	start int
}

type decodedMain struct {
	seq Seq
	ops []mainOp
}

type mainMarkerWire struct {
	Format int      `json:"format"`
	Type   string   `json:"type"`
	Seq    Seq      `json:"seq"`
	Writes []mainOp `json:"writes"`
}

type mainOp struct {
	Type    string
	Value   json.RawMessage
	ID      *uint64
	Ordinal *int
	Record  *DocumentCreate
}

func (o mainOp) MarshalJSON() ([]byte, error) {
	switch o.Type {
	case "conversation", "entry", "submission", "task":
		return json.Marshal(struct {
			Type  string          `json:"type"`
			Value json.RawMessage `json:"value"`
		}{o.Type, o.Value})
	case "document.retire":
		return json.Marshal(struct {
			Type string `json:"type"`
			ID   uint64 `json:"id"`
		}{o.Type, *o.ID})
	case "task.sidecar", "document.change":
		return json.Marshal(struct {
			Type    string `json:"type"`
			ID      uint64 `json:"id"`
			Ordinal int    `json:"ordinal"`
		}{o.Type, *o.ID, *o.Ordinal})
	case "document.create":
		return json.Marshal(struct {
			Type    string          `json:"type"`
			Record  *DocumentCreate `json:"record"`
			Ordinal int             `json:"ordinal"`
		}{o.Type, o.Record, *o.Ordinal})
	default:
		return nil, newError(msgUnknownMainOperation, o.Type)
	}
}

func (o *mainOp) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type    string          `json:"type"`
		Value   json.RawMessage `json:"value"`
		ID      *uint64         `json:"id"`
		Ordinal *int            `json:"ordinal"`
		Record  *DocumentCreate `json:"record"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	o.Type = raw.Type
	o.Value = raw.Value
	o.ID = raw.ID
	o.Ordinal = raw.Ordinal
	o.Record = raw.Record
	return nil
}

func (o mainOp) validate() error {
	switch o.Type {
	case "conversation", "entry", "submission", "task":
		if len(o.Value) == 0 {
			return newError(msgMainValueMissing, o.Type)
		}
	case "document.retire":
		if o.ID == nil {
			return newError(msgDocumentRetireMissingID)
		}
	case "task.sidecar", "document.change":
		if o.ID == nil || o.Ordinal == nil {
			return newError(msgMissingIDOrOrdinal, o.Type)
		}
	case "document.create":
		if o.Record == nil || o.Ordinal == nil {
			return newError(msgDocumentCreateMissing)
		}
	default:
		return newError(msgUnknownMainOperation, o.Type)
	}
	if o.Ordinal != nil && *o.Ordinal < 0 {
		return newError(msgNegativeOrdinal, o.Type)
	}
	return nil
}

type sidecarRecordWire struct {
	Format  int             `json:"format"`
	Type    string          `json:"type"`
	Seq     Seq             `json:"seq"`
	Ordinal int             `json:"ordinal"`
	Payload json.RawMessage `json:"payload"`
}

type sidecarPayloadWire struct {
	Type    string           `json:"type"`
	ID      *uint64          `json:"id,omitempty"`
	Value   json.RawMessage  `json:"value,omitempty"`
	Content *DocumentContent `json:"content,omitempty"`
}

type decodedSidecar struct {
	seq     Seq
	ordinal int
	payload sidecarPayloadWire
}

type encodedCommit struct {
	seq      Seq
	marker   []byte
	sidecars map[string][]byte
	prepared *PreparedCommit
}

type sidecarPosition struct {
	seq     Seq
	ordinal int
}

// OpenJSONL opens or creates one JSONL storage directory.
func OpenJSONL(dir string, options JSONLOptions) (*JSONLStorage, error) {
	if !options.ReadOnly {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, newError(msgCreateStorageDir, err)
		}
		if options.Fsync {
			mainPath := filepath.Join(dir, mainFileName)
			if err := appendBytes(mainPath, nil); err != nil {
				return nil, newError(msgCreateMainLog, err)
			}
			if err := flushFile(mainPath); err != nil {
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
			dir:                  dir,
			mainPath:             filepath.Join(dir, mainFileName),
			fsync:                options.Fsync,
			readOnly:             options.ReadOnly,
			memory:               NewMemoryStorage(),
			currentOnlyDocuments: map[DocumentID]bool{},
			liveTaskSidecars:     map[TaskID]bool{},
		}
		before := fileSize(storage.mainPath)
		err := storage.recover()
		if err == nil {
			storageLog.Infof("open jsonl dir=%s fsync=%t read_only=%t attempt=%d", dir, options.Fsync, options.ReadOnly, attempt)
			return storage, nil
		}
		lastErr = err
		if !options.ReadOnly || attempt == attempts || !errors.Is(err, ErrCorrupt) || fileSize(storage.mainPath) == before {
			return nil, err
		}
	}
	return nil, lastErr
}

func sidecarFileName(kind string, id uint64) string {
	return fmt.Sprintf("%s-%d.jsonl", kind, id)
}

func sidecarKey(file string, seq Seq, ordinal int) string {
	return fmt.Sprintf("%s:%d:%d", file, seq, ordinal)
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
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
		text := string(lineBytes)
		value, err := parse(text, lineNumber)
		if err != nil {
			return nil, 0, true, newError(msgCorruptCause, ErrCorrupt, err)
		}
		lines = append(lines, parsedLine[T]{value: value, start: offset})
		offset += newline + 1
	}
	return lines, int64(offset), true, nil
}

func (s *JSONLStorage) recover() error {
	mainLines, mainComplete, mainExists, err := readJSONLLines(s.mainPath, func(text string, line int) (decodedMain, error) {
		var marker mainMarkerWire
		if err := json.Unmarshal([]byte(text), &marker); err != nil {
			return decodedMain{}, newError(msgMalformedCommit, line, err)
		}
		if marker.Format != jsonlFormatVersion || marker.Type != "commit" || marker.Seq == 0 {
			return decodedMain{}, newError(msgInvalidCommitMarker, line)
		}
		for i := range marker.Writes {
			if err := marker.Writes[i].validate(); err != nil {
				return decodedMain{}, newError(msgInvalidWriteInCommit, marker.Seq, err)
			}
		}
		return decodedMain{seq: marker.Seq, ops: marker.Writes}, nil
	})
	if err != nil {
		return err
	}
	if mainExists && !s.readOnly && mainComplete < fileSize(s.mainPath) {
		if err := os.Truncate(s.mainPath, mainComplete); err != nil {
			return newError(msgTruncateTornCommit, err)
		}
	}
	previousSeq := Seq(0)
	for _, line := range mainLines {
		if line.value.seq <= previousSeq {
			return newError(msgCommitSequenceIncrease, ErrCorrupt)
		}
		previousSeq = line.value.seq
	}

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return newError(msgListStorageDir, err)
	}
	var sidecarNames []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasSuffix(name, reclaimSuffix) {
			if !s.readOnly {
				_ = os.Remove(filepath.Join(s.dir, name))
			}
			continue
		}
		if entry.Type().IsRegular() && sidecarFilePattern.MatchString(name) {
			sidecarNames = append(sidecarNames, name)
		}
	}
	sort.Strings(sidecarNames)

	type keyedRecord struct {
		data decodedSidecar
	}
	recordsByKey := map[string]keyedRecord{}
	fileLines := map[string][]parsedLine[decodedSidecar]{}
	for _, name := range sidecarNames {
		path := filepath.Join(s.dir, name)
		lines, complete, _, err := readJSONLLines(path, func(text string, line int) (decodedSidecar, error) {
			var wire sidecarRecordWire
			if err := json.Unmarshal([]byte(text), &wire); err != nil {
				return decodedSidecar{}, newError(msgMalformedSidecar, name, line, err)
			}
			if wire.Format != jsonlFormatVersion || wire.Type != "record" || wire.Seq == 0 || wire.Ordinal < 0 {
				return decodedSidecar{}, newError(msgInvalidSidecar, name, line)
			}
			var payload sidecarPayloadWire
			if err := json.Unmarshal(wire.Payload, &payload); err != nil {
				return decodedSidecar{}, newError(msgInvalidSidecarPayload, name, line, err)
			}
			if payload.Type != "task" && payload.Type != "document" {
				return decodedSidecar{}, newError(msgUnknownSidecarPayload, name, line)
			}
			return decodedSidecar{seq: wire.Seq, ordinal: wire.Ordinal, payload: payload}, nil
		})
		if err != nil {
			return err
		}
		if !s.readOnly && complete < fileSize(path) {
			if err := os.Truncate(path, complete); err != nil {
				return newError(msgTruncateTornSidecar, err)
			}
		}
		fileLines[name] = lines
		var previous *decodedSidecar
		for i := range lines {
			record := lines[i].value
			if previous != nil && (record.seq < previous.seq || (record.seq == previous.seq && record.ordinal <= previous.ordinal)) {
				return newError(msgSidecarOutOfOrder, ErrCorrupt, name)
			}
			previous = &lines[i].value
			recordsByKey[sidecarKey(name, record.seq, record.ordinal)] = keyedRecord{data: record}
		}
	}

	currentOnly := map[DocumentID]bool{}
	retired := map[DocumentID]bool{}
	finalTaskLive := map[TaskID]bool{}
	for _, marker := range mainLines {
		for _, op := range marker.value.ops {
			switch op.Type {
			case "document.create":
				if op.Record.Scope.Kind != "conversation" || op.Record.History == "latest" {
					currentOnly[op.Record.ID] = true
				}
			case "document.retire":
				retired[DocumentID(*op.ID)] = true
			case "task":
				var task TaskRecord
				if err := json.Unmarshal(op.Value, &task); err != nil {
					return newError(msgInvalidTask, ErrCorrupt, err)
				}
				finalTaskLive[task.ID] = false
			case "task.sidecar":
				finalTaskLive[TaskID(*op.ID)] = true
			}
		}
	}
	retiredCurrentOnly := map[DocumentID]bool{}
	for id := range retired {
		if currentOnly[id] {
			retiredCurrentOnly[id] = true
		}
	}

	latestBases := map[DocumentID]sidecarPosition{}
	for _, marker := range mainLines {
		for _, op := range marker.value.ops {
			if op.Type != "document.create" && op.Type != "document.change" {
				continue
			}
			var id DocumentID
			if op.Type == "document.create" {
				id = op.Record.ID
			} else {
				id = DocumentID(*op.ID)
			}
			if !currentOnly[id] || op.Ordinal == nil {
				continue
			}
			file := sidecarFileName("doc", uint64(id))
			key := sidecarKey(file, marker.value.seq, *op.Ordinal)
			record, ok := recordsByKey[key]
			if !ok || record.data.payload.Content == nil || record.data.payload.Content.Kind != "base" {
				continue
			}
			latestBases[id] = sidecarPosition{seq: marker.value.seq, ordinal: *op.Ordinal}
		}
	}

	confirmed := map[string]bool{}
	for _, marker := range mainLines {
		writes := make([]StorageWrite, 0, len(marker.value.ops))
		for _, op := range marker.value.ops {
			switch op.Type {
			case "conversation":
				var value ConversationRecord
				if err := json.Unmarshal(op.Value, &value); err != nil {
					return newError(msgInvalidConversation, ErrCorrupt, err)
				}
				writes = append(writes, StorageWrite{Type: WriteConversation, Conversation: &value})
			case "entry":
				var value EntryRecord
				if err := json.Unmarshal(op.Value, &value); err != nil {
					return newError(msgInvalidEntry, ErrCorrupt, err)
				}
				writes = append(writes, StorageWrite{Type: WriteEntry, Entry: &value})
			case "submission":
				var value SubmissionRecord
				if err := json.Unmarshal(op.Value, &value); err != nil {
					return newError(msgInvalidSubmission, ErrCorrupt, err)
				}
				writes = append(writes, StorageWrite{Type: WriteSubmission, Submission: &value})
			case "task":
				var value TaskRecord
				if err := json.Unmarshal(op.Value, &value); err != nil {
					return newError(msgInvalidTask, ErrCorrupt, err)
				}
				writes = append(writes, StorageWrite{Type: WriteTask, Task: &value})
			case "document.retire":
				writes = append(writes, StorageWrite{Type: WriteDocumentRetire, ID: DocumentID(*op.ID)})
			case "task.sidecar":
				id := TaskID(*op.ID)
				file := sidecarFileName("task", *op.ID)
				key := sidecarKey(file, marker.value.seq, *op.Ordinal)
				record, ok := recordsByKey[key]
				live := finalTaskLive[id]
				if !ok {
					if live {
						return newError(msgMissingTaskSidecar, ErrCorrupt, marker.value.seq)
					}
					continue
				}
				if confirmed[key] {
					return newError(msgSidecarConfirmedTwice, ErrCorrupt, key)
				}
				confirmed[key] = true
				if record.data.payload.Type != "task" || len(record.data.payload.Value) == 0 {
					return newError(msgTaskSidecarMismatch, ErrCorrupt, marker.value.seq)
				}
				var task TaskRecord
				if err := json.Unmarshal(record.data.payload.Value, &task); err != nil {
					return newError(msgInvalidTaskSidecar, ErrCorrupt, err)
				}
				if task.ID != id {
					return newError(msgTaskSidecarIDMismatch, ErrCorrupt, marker.value.seq)
				}
				if live && task.State.Status != TaskTerminal {
					writes = append(writes, StorageWrite{Type: WriteTask, Task: &task})
				}
			case "document.create", "document.change":
				var id DocumentID
				if op.Type == "document.create" {
					id = op.Record.ID
				} else {
					id = DocumentID(*op.ID)
				}
				file := sidecarFileName("doc", uint64(id))
				key := sidecarKey(file, marker.value.seq, *op.Ordinal)
				reclaimed := retiredCurrentOnly[id]
				if base, ok := latestBases[id]; ok &&
					(marker.value.seq < base.seq || (marker.value.seq == base.seq && *op.Ordinal < base.ordinal)) {
					reclaimed = true
				}
				record, ok := recordsByKey[key]
				var content *DocumentContent
				if ok {
					if confirmed[key] {
						return newError(msgSidecarConfirmedTwice, ErrCorrupt, key)
					}
					confirmed[key] = true
					if record.data.payload.Type != "document" || record.data.payload.ID == nil || DocumentID(*record.data.payload.ID) != id || record.data.payload.Content == nil {
						return newError(msgDocumentSidecarMismatch, ErrCorrupt, marker.value.seq)
					}
					content = record.data.payload.Content
				} else if !reclaimed {
					return newError(msgMissingDocumentSidecar, ErrCorrupt, file, marker.value.seq)
				}
				if op.Type == "document.create" {
					if reclaimed || content == nil {
						content = &DocumentContent{Version: 1, Kind: "base", Value: JSONObject{}}
					} else if content.Kind != "base" {
						return newError(msgDocumentCreationBase, ErrCorrupt, marker.value.seq)
					}
					writes = append(writes, StorageWrite{Type: WriteDocumentCreate, Record: op.Record, Content: content})
				} else if !reclaimed && content != nil {
					writes = append(writes, StorageWrite{Type: WriteDocumentChange, ID: id, Content: content})
				}
			}
		}
		prepared, err := s.memory.PrepareCommit(writes, marker.value.seq)
		if err != nil {
			return newError(msgInvalidCommittedState, ErrCorrupt, marker.value.seq, err)
		}
		prepared.Apply()
	}
	s.currentOnlyDocuments = currentOnly
	for id, live := range finalTaskLive {
		if live {
			s.liveTaskSidecars[id] = true
		}
	}
	for name, lines := range fileLines {
		seenUnconfirmed := false
		seen := map[string]bool{}
		for _, line := range lines {
			key := sidecarKey(name, line.value.seq, line.value.ordinal)
			if confirmed[key] {
				if seen[key] {
					return newError(msgSidecarConfirmedTwice, ErrCorrupt, key)
				}
				if seenUnconfirmed {
					return newError(msgConfirmedAfterUnconfirmed, ErrCorrupt, name)
				}
				seen[key] = true
			} else {
				seenUnconfirmed = true
			}
		}
	}
	s.memory.nextSeq = uint64(previousSeq) + 1
	if s.memory.nextSeq == 0 {
		s.memory.nextSeq = 1
	}
	s.memory.nextID = 2
	for id := range s.memory.state.recordTypes {
		if uint64(id)+1 > s.memory.nextID {
			s.memory.nextID = uint64(id) + 1
		}
	}

	if !s.readOnly {
		if err := s.reclaimRecovered(sidecarNames, fileLines, confirmed, retiredCurrentOnly, latestBases, finalTaskLive); err != nil {
			return err
		}
	}
	return nil
}

func encodeSidecarPayload(payload sidecarPayloadWire) json.RawMessage {
	data, _ := json.Marshal(payload)
	return data
}

func (s *JSONLStorage) reclaimRecovered(
	names []string,
	fileLines map[string][]parsedLine[decodedSidecar],
	confirmed map[string]bool,
	retiredCurrentOnly map[DocumentID]bool,
	latestBases map[DocumentID]sidecarPosition,
	finalTaskLive map[TaskID]bool,
) error {
	for _, name := range names {
		lines := fileLines[name]
		var retained []parsedLine[decodedSidecar]
		removeAll := false
		if strings.HasPrefix(name, "task-") {
			idNumber, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(name, "task-"), ".jsonl"), 10, 64)
			if live, ok := finalTaskLive[TaskID(idNumber)]; ok && !live {
				removeAll = true
			}
		}
		docID := DocumentID(0)
		isDoc := strings.HasPrefix(name, "doc-")
		if isDoc {
			idNumber, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(name, "doc-"), ".jsonl"), 10, 64)
			docID = DocumentID(idNumber)
			if retiredCurrentOnly[docID] {
				removeAll = true
			}
		}
		if removeAll {
			path := filepath.Join(s.dir, name)
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return newError(msgRemoveReclaimed, err)
			}
			continue
		}
		base, hasBase := latestBases[docID]
		for _, line := range lines {
			key := sidecarKey(name, line.value.seq, line.value.ordinal)
			if !confirmed[key] {
				continue
			}
			if isDoc && hasBase &&
				(line.value.seq < base.seq || (line.value.seq == base.seq && line.value.ordinal < base.ordinal)) {
				continue
			}
			retained = append(retained, line)
		}
		if len(retained) == len(lines) {
			continue
		}
		path := filepath.Join(s.dir, name)
		if len(retained) == 0 {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return newError(msgRemoveReclaimed, err)
			}
			continue
		}
		var content bytes.Buffer
		for _, line := range retained {
			record := sidecarRecordWire{
				Format:  jsonlFormatVersion,
				Type:    "record",
				Seq:     line.value.seq,
				Ordinal: line.value.ordinal,
				Payload: encodeSidecarPayload(line.value.payload),
			}
			data, err := json.Marshal(record)
			if err != nil {
				return newError(msgEncodeReclaimed, err)
			}
			content.Write(data)
			content.WriteByte('\n')
		}
		if err := s.replaceFile(path, content.Bytes()); err != nil {
			return err
		}
	}
	return nil
}

func (s *JSONLStorage) replaceFile(path string, content []byte) error {
	temp := path + reclaimSuffix
	if err := os.WriteFile(temp, content, 0o600); err != nil {
		return newError(msgWriteReclaimed, err)
	}
	if s.fsync {
		if err := flushFile(temp); err != nil {
			_ = os.Remove(temp)
			return err
		}
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return newError(msgReplaceReclaimed, err)
	}
	if s.fsync {
		if err := syncDirectory(s.dir); err != nil {
			return err
		}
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

// Commit appends sidecar records first, then every batch marker in one write.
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
	commits := make([]encodedCommit, 0, len(batches))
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
		commit, err := s.encodeCommit(prepared)
		if err != nil {
			return CommitResult{}, err
		}
		commit.prepared = prepared
		// Apply each batch before preparing the next so sequence numbers and
		// validation observe the state the earlier batches leave.
		prepared.Apply()
		commits = append(commits, commit)
	}
	if len(commits) == 0 {
		return CommitResult{Refused: refused}, nil
	}
	if err := s.appendCommits(commits); err != nil {
		s.poisoned = err
		return CommitResult{}, newError(msgPoisonedCause, ErrPoisoned, err)
	}
	for index := range commits {
		receive(index, commits[index].seq)
	}
	s.reclaimAfterCommit(commits)
	return CommitResult{Stored: len(commits), Refused: refused}, nil
}

func (s *JSONLStorage) appendCommits(commits []encodedCommit) error {
	contents := map[string][]byte{}
	for _, commit := range commits {
		for file, content := range commit.sidecars {
			contents[file] = append(contents[file], content...)
		}
	}
	files := make([]string, 0, len(contents))
	for file := range contents {
		files = append(files, file)
	}
	sort.Strings(files)
	for _, file := range files {
		path := filepath.Join(s.dir, file)
		if err := appendBytes(path, contents[file]); err != nil {
			return newError(msgAppendToFile, file, err)
		}
		if s.fsync {
			if err := flushFile(path); err != nil {
				return err
			}
		}
	}
	if s.fsync {
		if err := syncDirectory(s.dir); err != nil {
			return err
		}
	}
	var mainContent []byte
	for _, commit := range commits {
		mainContent = append(mainContent, commit.marker...)
	}
	if err := appendBytes(s.mainPath, mainContent); err != nil {
		return newError(msgAppendToFile, mainFileName, err)
	}
	if s.fsync {
		if err := flushFile(s.mainPath); err != nil {
			return err
		}
		if err := syncDirectory(s.dir); err != nil {
			return err
		}
	}
	return nil
}

func appendBytes(path string, content []byte) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(content); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func (s *JSONLStorage) encodeCommit(prepared *PreparedCommit) (encodedCommit, error) {
	commit := encodedCommit{seq: prepared.seq, sidecars: map[string][]byte{}}
	var operations []mainOp
	nextOrdinal := 0
	addSidecar := func(file string, payload sidecarPayloadWire) int {
		ordinal := nextOrdinal
		nextOrdinal++
		record := sidecarRecordWire{
			Format:  jsonlFormatVersion,
			Type:    "record",
			Seq:     prepared.seq,
			Ordinal: ordinal,
			Payload: encodeSidecarPayload(payload),
		}
		data, err := json.Marshal(record)
		if err == nil {
			data = append(data, '\n')
			commit.sidecars[file] = append(commit.sidecars[file], data...)
		}
		return ordinal
	}
	for _, write := range prepared.writes {
		switch write.Type {
		case WriteConversation:
			data, err := json.Marshal(write.Conversation)
			if err != nil {
				return encodedCommit{}, err
			}
			operations = append(operations, mainOp{Type: "conversation", Value: data})
		case WriteEntry:
			data, err := json.Marshal(write.Entry)
			if err != nil {
				return encodedCommit{}, err
			}
			operations = append(operations, mainOp{Type: "entry", Value: data})
		case WriteSubmission:
			data, err := json.Marshal(write.Submission)
			if err != nil {
				return encodedCommit{}, err
			}
			operations = append(operations, mainOp{Type: "submission", Value: data})
		case WriteTask:
			if write.Task.State.Status == TaskTerminal {
				data, err := json.Marshal(write.Task)
				if err != nil {
					return encodedCommit{}, err
				}
				operations = append(operations, mainOp{Type: "task", Value: data})
			} else {
				file := sidecarFileName("task", uint64(write.Task.ID))
				data, err := json.Marshal(write.Task)
				if err != nil {
					return encodedCommit{}, err
				}
				ordinal := addSidecar(file, sidecarPayloadWire{Type: "task", Value: data})
				id := uint64(write.Task.ID)
				operations = append(operations, mainOp{Type: "task.sidecar", ID: &id, Ordinal: &ordinal})
			}
		case WriteDocumentCreate:
			file := sidecarFileName("doc", uint64(write.Record.ID))
			id := uint64(write.Record.ID)
			ordinal := addSidecar(file, sidecarPayloadWire{Type: "document", ID: &id, Content: write.Content})
			operations = append(operations, mainOp{Type: "document.create", Record: write.Record, Ordinal: &ordinal})
		case WriteDocumentChange:
			file := sidecarFileName("doc", uint64(write.ID))
			id := uint64(write.ID)
			ordinal := addSidecar(file, sidecarPayloadWire{Type: "document", ID: &id, Content: write.Content})
			operations = append(operations, mainOp{Type: "document.change", ID: &id, Ordinal: &ordinal})
		case WriteDocumentRetire:
			id := uint64(write.ID)
			operations = append(operations, mainOp{Type: "document.retire", ID: &id})
		case WriteDocumentCopy:
			return encodedCommit{}, newError(msgUnresolvedDocumentCopy)
		default:
			return encodedCommit{}, newError(msgUnknownWriteType, write.Type)
		}
	}
	marker := mainMarkerWire{Format: jsonlFormatVersion, Type: "commit", Seq: prepared.seq, Writes: operations}
	data, err := json.Marshal(marker)
	if err != nil {
		return encodedCommit{}, err
	}
	data = append(data, '\n')
	commit.marker = data
	return commit, nil
}

func (s *JSONLStorage) reclaimAfterCommit(commits []encodedCommit) {
	type replacement struct {
		file    string
		content []byte
		remove  bool
	}
	replacements := map[string]replacement{}
	for _, commit := range commits {
		for _, write := range commit.prepared.writes {
			switch write.Type {
			case WriteTask:
				if write.Task != nil && write.Task.State.Status == TaskTerminal {
					file := sidecarFileName("task", uint64(write.Task.ID))
					if s.liveTaskSidecars[write.Task.ID] || commit.sidecars[file] != nil {
						replacements[file] = replacement{file: file, remove: true}
					}
					delete(s.liveTaskSidecars, write.Task.ID)
				} else if write.Task != nil {
					s.liveTaskSidecars[write.Task.ID] = true
				}
			case WriteDocumentCreate:
				if write.Record != nil && (write.Record.Scope.Kind != "conversation" || write.Record.History == "latest") {
					s.currentOnlyDocuments[write.Record.ID] = true
					if write.Content != nil && write.Content.Kind == "base" {
						file := sidecarFileName("doc", uint64(write.Record.ID))
						replacements[file] = replacement{file: file, content: commit.sidecars[file]}
					}
				}
			case WriteDocumentChange:
				if write.Content != nil && write.Content.Kind == "base" && s.currentOnlyDocuments[write.ID] {
					file := sidecarFileName("doc", uint64(write.ID))
					replacements[file] = replacement{file: file, content: commit.sidecars[file]}
				}
			case WriteDocumentRetire:
				if s.currentOnlyDocuments[write.ID] {
					file := sidecarFileName("doc", uint64(write.ID))
					replacements[file] = replacement{file: file, remove: true}
				}
			}
		}
	}
	for _, change := range replacements {
		path := filepath.Join(s.dir, change.file)
		if change.remove {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				continue
			}
			if s.fsync {
				_ = syncDirectory(s.dir)
			}
			continue
		}
		if len(change.content) == 0 {
			continue
		}
		_ = s.replaceFile(path, change.content)
	}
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
	storageLog.Infof("close jsonl dir=%s err=%v", s.dir, err)
	return err
}

// PruneCompacted rewrites main.jsonl to the checkpoint marker and the entries
// it kept, then folds only the surviving commits into a fresh memory state.
// Each surviving marker keeps its original sequence so sidecar records still
// match their keys.
// The log remains authoritative: a failed rewrite leaves it untouched and
// poisons this storage instance so it must be reopened.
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
	mainLines, _, _, err := readJSONLLines(s.mainPath, func(text string, line int) (decodedMain, error) {
		var wire mainMarkerWire
		if err := json.Unmarshal([]byte(text), &wire); err != nil {
			return decodedMain{}, newError(msgMalformedCommit, line, err)
		}
		return decodedMain{seq: wire.Seq, ops: wire.Writes}, nil
	})
	if err != nil {
		return err
	}
	var ordered []decodedMain
	for _, line := range mainLines {
		if line.value.seq > entry.CommitSeq {
			ordered = append(ordered, line.value)
			continue
		}
		ops, err := pruneMainOps(line.value.ops, marker, head)
		if err != nil {
			return err
		}
		if len(ops) > 0 {
			ordered = append(ordered, decodedMain{seq: line.value.seq, ops: ops})
		}
	}
	var kept []byte
	for _, line := range ordered {
		markerBytes, err := json.Marshal(mainMarkerWire{Format: jsonlFormatVersion, Type: "commit", Seq: line.seq, Writes: line.ops})
		if err != nil {
			return err
		}
		kept = append(kept, markerBytes...)
		kept = append(kept, '\n')
	}
	if err := replaceFileWithContent(s.dir, mainFileName, kept, s.fsync); err != nil {
		s.poisoned = newError(msgPruneRewriteFailed, ErrPoisoned, err)
		return s.poisoned
	}
	s.memory = NewMemoryStorage()
	return s.recover()
}

func pruneMainOps(ops []mainOp, marker, head EntryID) ([]mainOp, error) {
	kept := make([]mainOp, 0, len(ops))
	for _, op := range ops {
		if op.Type != "entry" || len(op.Value) == 0 {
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
