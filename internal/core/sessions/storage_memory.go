package sessions

import (
	"context"
	"fmt"
	"sort"
)

type documentRevision struct {
	content DocumentContent
	seq     Seq
}

type storedDocumentState struct {
	record    DocumentRecord
	revisions []documentRevision
}

type documentAddressIndex struct {
	ids       []DocumentID
	currentID *DocumentID
}

type memoryState struct {
	recordTypes map[ID]string

	conversations                      map[ConversationID]ConversationRecord
	conversationIDs                    []ConversationID
	conversationIDsByOwnerConversation map[ConversationID][]ConversationID
	conversationIDsByOwnerTask         map[TaskID][]ConversationID

	entries        map[EntryID]EntryRecord
	entryIDs       map[ConversationID][]EntryID
	headEntryIDs   map[ConversationID][]EntryID
	entryCommitSeq map[EntryID]Seq

	tasks           map[TaskID]TaskRecord
	taskIDs         []TaskID
	taskIDsByStatus map[TaskStatus][]TaskID

	submissions            map[SubmissionID]SubmissionRecord
	submissionIDs          []SubmissionID
	submissionIDsByStatus  map[string][]SubmissionID
	submissionIDsByRequest map[ConversationID]map[string]SubmissionID

	documents          map[DocumentID]*storedDocumentState
	documentAddresses  map[string]*documentAddressIndex
	documentIDsByScope map[string][]DocumentID
}

// MemoryStorage is the detached, validating reference implementation of Storage.
type MemoryStorage struct {
	state   memoryState
	nextID  uint64
	nextSeq uint64
	closed  bool
}

// NewMemoryStorage returns an empty reference storage.
func NewMemoryStorage() *MemoryStorage {
	storage := &MemoryStorage{nextID: 2, nextSeq: 1}
	storage.reset()
	return storage
}

func (s *MemoryStorage) reset() {
	s.state = memoryState{
		recordTypes:                        map[ID]string{},
		conversations:                      map[ConversationID]ConversationRecord{},
		conversationIDsByOwnerConversation: map[ConversationID][]ConversationID{},
		conversationIDsByOwnerTask:         map[TaskID][]ConversationID{},
		entries:                            map[EntryID]EntryRecord{},
		entryIDs:                           map[ConversationID][]EntryID{},
		headEntryIDs:                       map[ConversationID][]EntryID{},
		entryCommitSeq:                     map[EntryID]Seq{},
		tasks:                              map[TaskID]TaskRecord{},
		taskIDsByStatus:                    map[TaskStatus][]TaskID{},
		submissions:                        map[SubmissionID]SubmissionRecord{},
		submissionIDsByStatus:              map[string][]SubmissionID{},
		submissionIDsByRequest:             map[ConversationID]map[string]SubmissionID{},
		documents:                          map[DocumentID]*storedDocumentState{},
		documentAddresses:                  map[string]*documentAddressIndex{},
		documentIDsByScope:                 map[string][]DocumentID{},
	}
	for _, status := range []TaskStatus{TaskPending, TaskRunning, TaskWaiting, TaskSleeping, TaskCompleting, TaskTerminal} {
		s.state.taskIDsByStatus[status] = nil
	}
	for _, status := range []string{"queued", "placed", "done", "unanswered"} {
		s.state.submissionIDsByStatus[status] = nil
	}
}

func insertSorted[T ~uint64](ids *[]T, id T) {
	list := *ids
	index, found := binarySearch(list, id)
	if found {
		return
	}
	list = append(list, 0)
	copy(list[index+1:], list[index:])
	list[index] = id
	*ids = list
}

func removeSorted[T ~uint64](ids *[]T, id T) {
	list := *ids
	index, found := binarySearch(list, id)
	if !found {
		return
	}
	list = append(list[:index], list[index+1:]...)
	*ids = list
}

func binarySearch[T ~uint64](ids []T, target T) (int, bool) {
	low, high := 0, len(ids)
	for low < high {
		middle := (low + high) / 2
		if ids[middle] < target {
			low = middle + 1
		} else {
			high = middle
		}
	}
	if low < len(ids) && ids[low] == target {
		return low, true
	}
	return low, false
}

func lowerBound[T ~uint64](ids []T, target T) int {
	index, found := binarySearch(ids, target)
	if found {
		return index
	}
	return index
}

func upperBound[T ~uint64](ids []T, target T) int {
	low, high := 0, len(ids)
	for low < high {
		middle := (low + high) / 2
		if ids[middle] <= target {
			low = middle + 1
		} else {
			high = middle
		}
	}
	return low
}

func scopeKey(scope DocumentScope) string {
	switch scope.Kind {
	case "conversation":
		var id ConversationID
		if scope.ConversationID != nil {
			id = *scope.ConversationID
		}
		return fmt.Sprintf(`["conversation",%d]`, id)
	case "task":
		var id TaskID
		if scope.TaskID != nil {
			id = *scope.TaskID
		}
		return fmt.Sprintf(`["task",%d]`, id)
	default:
		return `["session"]`
	}
}

func addressKey(address DocumentAddress) string {
	key := "null"
	if address.Key != "" {
		key = fmt.Sprintf("%q", address.Key)
	}
	scope := scopeKey(address.Scope)
	return fmt.Sprintf("[%q,%s,%s]", address.Kind, scope, key)
}

func recordAddressKey(record *DocumentCreate) string {
	return addressKey(DocumentAddress{Kind: record.Kind, Scope: record.Scope, Key: record.Key})
}

func isCurrentOnly(record *DocumentRecord) bool {
	return record.Scope.Kind != "conversation" || record.History == "latest"
}

func isAliveAt(record *DocumentRecord, at DocumentPoint) bool {
	if at.Current {
		return record.RetiredAt == nil
	}
	if record.CreatedAt > at.Seq {
		return false
	}
	return record.RetiredAt == nil || at.Seq < *record.RetiredAt
}

func (s *MemoryStorage) assertOpen() error {
	if s.closed {
		return newError(msgMemoryClosed, ErrClosed)
	}
	return nil
}

// Commit applies every batch in order and stops at the first refused batch.
func (s *MemoryStorage) Commit(ctx context.Context, batches [][]StorageWrite, receive func(int, Seq)) (CommitResult, error) {
	if err := s.assertOpen(); err != nil {
		return CommitResult{}, err
	}
	seqs := make([]Seq, 0, len(batches))
	var refused error
	for _, writes := range batches {
		if err := ctx.Err(); err != nil {
			for i, seq := range seqs {
				receive(i, seq)
			}
			return CommitResult{}, err
		}
		prepared, err := s.PrepareCommit(writes, Seq(s.nextSeq))
		if err != nil {
			refused = err
			break
		}
		seqs = append(seqs, prepared.Apply())
	}
	for i, seq := range seqs {
		receive(i, seq)
	}
	return CommitResult{Stored: len(seqs), Refused: refused}, nil
}

// PreparedCommit is a validated, detached state mutation.
type PreparedCommit struct {
	storage *MemoryStorage
	writes  []StorageWrite
	actions map[DocumentID]documentAction
	seq     Seq
	applied bool
}

type documentAction struct {
	create  *DocumentCreate
	content *DocumentContent
	retire  bool
}

// PrepareCommit validates and detaches one commit without changing state.
func (s *MemoryStorage) PrepareCommit(writes []StorageWrite, seq Seq) (*PreparedCommit, error) {
	if err := s.assertOpen(); err != nil {
		return nil, err
	}
	if seq == 0 || uint64(seq) < s.nextSeq {
		return nil, newError(msgCommitSequence, seq)
	}
	detached := make([]StorageWrite, len(writes))
	for i := range writes {
		detached[i] = *cloneStorageWrite(&writes[i])
	}
	resolved := make([]StorageWrite, 0, len(detached))
	for i := range detached {
		write := detached[i]
		if write.Type == WriteDocumentCopy {
			resolvedWrite, err := s.resolveDocumentCopy(&write, detached)
			if err != nil {
				return nil, err
			}
			write = resolvedWrite
		}
		resolved = append(resolved, write)
	}
	if err := s.checkGlobalIDs(resolved); err != nil {
		return nil, err
	}
	actions, err := prepareDocumentActions(resolved)
	if err != nil {
		return nil, err
	}
	if err := s.checkDocumentActions(actions); err != nil {
		return nil, err
	}
	return &PreparedCommit{storage: s, writes: resolved, actions: actions, seq: seq}, nil
}

func (s *MemoryStorage) resolveDocumentCopy(write *StorageWrite, batch []StorageWrite) (StorageWrite, error) {
	changed := map[DocumentID]bool{}
	for _, candidate := range batch {
		switch candidate.Type {
		case WriteDocumentCreate, WriteDocumentCopy:
			if candidate.Record != nil {
				changed[candidate.Record.ID] = true
			}
		case WriteDocumentChange, WriteDocumentRetire:
			changed[candidate.ID] = true
		}
	}
	if write.Source == nil || write.Record == nil {
		return StorageWrite{}, newError(msgDocumentCopyMissing)
	}
	if changed[write.Source.ID] {
		return StorageWrite{}, newError(msgForkSourceChanged, write.Source.ID)
	}
	stored := s.materializeDocument(write.Source.ID, write.Source.At)
	if stored == nil {
		return StorageWrite{}, newError(msgForkSourceUnreadable, write.Source.ID)
	}
	source := stored.Record
	target := *write.Record
	if source.Scope.Kind != "conversation" || target.Scope.Kind != "conversation" ||
		source.Kind != target.Kind || source.Key != target.Key ||
		source.History != target.History || source.Fork != target.Fork {
		return StorageWrite{}, newError(msgForkSourceMismatch, write.Source.ID)
	}
	return StorageWrite{
		Type:   WriteDocumentCreate,
		Record: &target,
		Content: &DocumentContent{
			Version: stored.Version,
			Kind:    "base",
			Value:   cloneJSONObject(stored.Value),
		},
	}, nil
}

// Apply commits the prepared state and returns its sequence.
func (p *PreparedCommit) Apply() Seq {
	if p.applied {
		return p.seq
	}
	p.applied = true
	p.storage.applyPreparedCommit(p.writes, p.actions, p.seq)
	return p.seq
}

func (s *MemoryStorage) applyPreparedCommit(writes []StorageWrite, actions map[DocumentID]documentAction, seq Seq) {
	for i := range writes {
		write := writes[i]
		switch write.Type {
		case WriteConversation:
			if write.Conversation == nil {
				continue
			}
			record := *write.Conversation
			s.state.recordTypes[ID(record.ID)] = "conversation"
			s.state.conversations[record.ID] = record
			insertSorted(&s.state.conversationIDs, record.ID)
			if record.Owner != nil {
				conversationIDs := s.state.conversationIDsByOwnerConversation[record.Owner.ConversationID]
				insertSorted(&conversationIDs, record.ID)
				s.state.conversationIDsByOwnerConversation[record.Owner.ConversationID] = conversationIDs
				taskIDs := s.state.conversationIDsByOwnerTask[record.Owner.TaskID]
				insertSorted(&taskIDs, record.ID)
				s.state.conversationIDsByOwnerTask[record.Owner.TaskID] = taskIDs
			}
			s.raiseID(ID(record.ID))
		case WriteEntry:
			if write.Entry == nil {
				continue
			}
			record := *write.Entry
			s.state.recordTypes[ID(record.ID)] = "entry"
			s.state.entries[record.ID] = record
			s.state.entryCommitSeq[record.ID] = seq
			entryIDs := s.state.entryIDs[record.ConversationID]
			insertSorted(&entryIDs, record.ID)
			s.state.entryIDs[record.ConversationID] = entryIDs
			if record.Head != nil {
				headIDs := s.state.headEntryIDs[record.ConversationID]
				insertSorted(&headIDs, record.ID)
				s.state.headEntryIDs[record.ConversationID] = headIDs
			}
			s.raiseID(ID(record.ID))
		case WriteTask:
			if write.Task == nil {
				continue
			}
			record := *write.Task
			s.state.recordTypes[ID(record.ID)] = "task"
			previous, exists := s.state.tasks[record.ID]
			if !exists {
				insertSorted(&s.state.taskIDs, record.ID)
				statusIDs := s.state.taskIDsByStatus[record.State.Status]
				insertSorted(&statusIDs, record.ID)
				s.state.taskIDsByStatus[record.State.Status] = statusIDs
			} else if previous.State.Status != record.State.Status {
				statusIDs := s.state.taskIDsByStatus[previous.State.Status]
				removeSorted(&statusIDs, record.ID)
				s.state.taskIDsByStatus[previous.State.Status] = statusIDs
				statusIDs = s.state.taskIDsByStatus[record.State.Status]
				insertSorted(&statusIDs, record.ID)
				s.state.taskIDsByStatus[record.State.Status] = statusIDs
			}
			s.state.tasks[record.ID] = record
			s.raiseID(ID(record.ID))
		case WriteSubmission:
			if write.Submission == nil {
				continue
			}
			record := *write.Submission
			s.state.recordTypes[ID(record.ID)] = "submission"
			previous, exists := s.state.submissions[record.ID]
			if !exists {
				insertSorted(&s.state.submissionIDs, record.ID)
				statusIDs := s.state.submissionIDsByStatus[record.Status]
				insertSorted(&statusIDs, record.ID)
				s.state.submissionIDsByStatus[record.Status] = statusIDs
			} else if previous.Status != record.Status {
				statusIDs := s.state.submissionIDsByStatus[previous.Status]
				removeSorted(&statusIDs, record.ID)
				s.state.submissionIDsByStatus[previous.Status] = statusIDs
				statusIDs = s.state.submissionIDsByStatus[record.Status]
				insertSorted(&statusIDs, record.ID)
				s.state.submissionIDsByStatus[record.Status] = statusIDs
			}
			if record.RequestID != "" {
				requests := s.state.submissionIDsByRequest[record.ConversationID]
				if requests == nil {
					requests = map[string]SubmissionID{}
					s.state.submissionIDsByRequest[record.ConversationID] = requests
				}
				requests[record.RequestID] = record.ID
			}
			s.state.submissions[record.ID] = record
			s.raiseID(ID(record.ID))
		case WriteDocumentCreate, WriteDocumentChange, WriteDocumentRetire:
			// Applied together after all records so document copies see the
			// batch's state and validation order matches durable.
		}
	}
	s.applyDocumentActions(actions, seq)
	s.nextSeq = uint64(seq) + 1
}

func (s *MemoryStorage) applyDocumentActions(actions map[DocumentID]documentAction, seq Seq) {
	ids := make([]DocumentID, 0, len(actions))
	for id := range actions {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		action := actions[id]
		stored := s.state.documents[id]
		if action.create != nil {
			record := DocumentRecord{
				ID:        action.create.ID,
				Kind:      action.create.Kind,
				Key:       action.create.Key,
				Scope:     action.create.Scope,
				History:   action.create.History,
				Fork:      action.create.Fork,
				CreatedAt: seq,
			}
			if action.retire {
				retired := seq
				record.RetiredAt = &retired
			}
			stored = &storedDocumentState{record: record, revisions: []documentRevision{{content: *action.content, seq: seq}}}
			s.state.recordTypes[ID(id)] = "document"
			s.state.documents[id] = stored
			key := recordAddressKey(action.create)
			address := s.state.documentAddresses[key]
			if address == nil {
				address = &documentAddressIndex{}
				s.state.documentAddresses[key] = address
			}
			insertSorted(&address.ids, id)
			scope := scopeKey(record.Scope)
			scopeIDs := s.state.documentIDsByScope[scope]
			insertSorted(&scopeIDs, id)
			s.state.documentIDsByScope[scope] = scopeIDs
			s.raiseID(ID(id))
		} else if action.content != nil && stored != nil {
			if action.content.Kind == "base" && isCurrentOnly(&stored.record) {
				stored.revisions = []documentRevision{{content: *action.content, seq: seq}}
			} else {
				stored.revisions = append(stored.revisions, documentRevision{content: *action.content, seq: seq})
			}
		}
		if action.retire {
			if action.create == nil && stored != nil {
				retired := seq
				stored.record.RetiredAt = &retired
			}
			if stored != nil && isCurrentOnly(&stored.record) {
				stored.revisions = nil
			}
		}
		if stored != nil && (action.create != nil || action.retire) {
			create := stored.record.Create()
			address := s.state.documentAddresses[recordAddressKey(&create)]
			if address != nil {
				if action.retire && address.currentID != nil && *address.currentID == id {
					address.currentID = nil
				}
				if action.create != nil && !action.retire {
					current := id
					address.currentID = &current
				}
			}
		}
	}
}

func (s *MemoryStorage) raiseID(id ID) {
	if uint64(id)+1 > s.nextID {
		s.nextID = uint64(id) + 1
	}
}

func (s *MemoryStorage) checkGlobalIDs(writes []StorageWrite) error {
	claimed := map[ID]string{}
	for _, write := range writes {
		if write.Type == WriteDocumentChange || write.Type == WriteDocumentRetire {
			continue
		}
		table := string(write.Type)
		var id ID
		switch write.Type {
		case WriteDocumentCreate, WriteDocumentCopy:
			if write.Record == nil {
				return newError(msgDocumentWriteMissing)
			}
			table = "document"
			id = ID(write.Record.ID)
		case WriteConversation:
			if write.Conversation == nil {
				return newError(msgConversationWriteMissing)
			}
			id = ID(write.Conversation.ID)
		case WriteEntry:
			if write.Entry == nil {
				return newError(msgEntryWriteMissing)
			}
			id = ID(write.Entry.ID)
		case WriteTask:
			if write.Task == nil {
				return newError(msgTaskWriteMissing)
			}
			id = ID(write.Task.ID)
		case WriteSubmission:
			if write.Submission == nil {
				return newError(msgSubmissionWriteMissing)
			}
			id = ID(write.Submission.ID)
		default:
			return newError(msgUnknownStorageWrite, write.Type)
		}
		existing, hasExisting := s.state.recordTypes[id]
		earlier, hasEarlier := claimed[id]
		if table == "conversation" || table == "entry" || table == "document" {
			if hasExisting {
				return newError(msgIDBelongs, id, existing)
			}
			if hasEarlier {
				return newError(msgIDWrittenTwice, id)
			}
		} else {
			if hasExisting && existing != table {
				return newError(msgIDBelongs, id, existing)
			}
			if hasEarlier && earlier != table {
				return newError(msgIDTwoRecordTypes, id)
			}
		}
		claimed[id] = table
	}
	return nil
}

func prepareDocumentActions(writes []StorageWrite) (map[DocumentID]documentAction, error) {
	actions := map[DocumentID]documentAction{}
	for _, write := range writes {
		var id DocumentID
		switch write.Type {
		case WriteDocumentCreate:
			if write.Record == nil {
				return nil, newError(msgDocCreateMissingRecord)
			}
			if write.Content == nil {
				return nil, newError(msgDocCreateMissingContent)
			}
			id = write.Record.ID
		case WriteDocumentChange:
			if write.Content == nil {
				return nil, newError(msgDocChangeMissingContent)
			}
			id = write.ID
		case WriteDocumentRetire:
			id = write.ID
		default:
			continue
		}
		action := actions[id]
		switch write.Type {
		case WriteDocumentCreate:
			if action.create != nil || action.content != nil {
				return nil, newError(msgDocMultipleContent, id)
			}
			action.create = write.Record
			action.content = write.Content
		case WriteDocumentChange:
			if action.content != nil {
				return nil, newError(msgDocMultipleContent, id)
			}
			action.content = write.Content
		case WriteDocumentRetire:
			if action.retire {
				return nil, newError(msgDocRetiredTwice, id)
			}
			action.retire = true
		}
		actions[id] = action
	}
	return actions, nil
}

func (s *MemoryStorage) checkDocumentActions(actions map[DocumentID]documentAction) error {
	liveCounts := map[string]int{}
	ids := make([]DocumentID, 0, len(actions))
	for id := range actions {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		action := actions[id]
		existing := s.state.documents[id]
		if action.create == nil && existing == nil {
			return newError(msgUnknownDocument, id)
		}
		if action.create != nil && existing != nil {
			return newError(msgDocumentAlreadyExists, id)
		}
		if existing != nil && existing.record.RetiredAt != nil {
			return newError(msgDocumentRetired, id)
		}
		var previous *documentRevision
		if existing != nil && len(existing.revisions) > 0 {
			previous = &existing.revisions[len(existing.revisions)-1]
		}
		if action.content != nil && action.content.Kind == "delta" {
			if previous == nil {
				return newError(msgDocDeltaNoBase, id)
			}
			if previous.content.Version != action.content.Version {
				return newError(msgDocVersionNeedsBase, id)
			}
		}
		var key string
		if action.create == nil {
			create := existing.record.Create()
			key = recordAddressKey(&create)
		} else {
			key = recordAddressKey(action.create)
		}
		currentID := s.state.documentAddresses[key]
		live, set := liveCounts[key]
		if !set {
			if currentID != nil && currentID.currentID != nil {
				live = 1
			}
		}
		if action.retire && currentID != nil && currentID.currentID != nil && *currentID.currentID == id {
			live--
		}
		if action.create != nil && !action.retire {
			live++
		}
		liveCounts[key] = live
	}
	for _, live := range liveCounts {
		if live > 1 {
			return newError(msgDocAddressCurrent)
		}
	}
	return nil
}

// MintID returns the next ID from the global namespace.
func (s *MemoryStorage) MintID(context.Context) (ID, error) {
	if err := s.assertOpen(); err != nil {
		return 0, err
	}
	id := ID(s.nextID)
	s.nextID++
	return id, nil
}

func (s *MemoryStorage) Conversation(_ context.Context, id ConversationID) (*ConversationRecord, error) {
	if err := s.assertOpen(); err != nil {
		return nil, err
	}
	record, ok := s.state.conversations[id]
	if !ok {
		return nil, nil //nolint:nilnil // nil result means not found
	}
	cloned := cloneConversation(record)
	return &cloned, nil
}

func (s *MemoryStorage) ScanConversations(_ context.Context, query ConversationQuery, limit int, cursor *Cursor) (Page[ConversationRecord], error) {
	if err := s.assertOpen(); err != nil {
		return Page[ConversationRecord]{}, err
	}
	order, after, err := scanStart(query.Order, cursor, Ascending)
	if err != nil {
		return Page[ConversationRecord]{}, err
	}
	var source []ConversationID
	switch {
	case query.OwnerTaskID != nil:
		source = s.state.conversationIDsByOwnerTask[*query.OwnerTaskID]
	case query.OwnerConversationID != nil:
		source = s.state.conversationIDsByOwnerConversation[*query.OwnerConversationID]
	default:
		source = s.state.conversationIDs
	}
	values := make([]ConversationRecord, 0, limit)
	for i := 0; i < len(source); i++ {
		index := i
		if order == Descending {
			index = len(source) - 1 - i
		}
		id := source[index]
		if after != nil && (order == Ascending && ID(id) <= *after || order == Descending && ID(id) >= *after) {
			continue
		}
		record := s.state.conversations[id]
		if query.OwnerConversationID != nil && (record.Owner == nil || record.Owner.ConversationID != *query.OwnerConversationID) {
			continue
		}
		if query.OwnerTaskID != nil && (record.Owner == nil || record.Owner.TaskID != *query.OwnerTaskID) {
			continue
		}
		values = append(values, cloneConversation(record))
		if len(values) > limit {
			break
		}
	}
	return pageOf(values, limit, order, func(record ConversationRecord) ConversationID { return record.ID }), nil
}

func (s *MemoryStorage) Entry(_ context.Context, id EntryID) (*StoredEntry, error) {
	if err := s.assertOpen(); err != nil {
		return nil, err
	}
	entry, ok := s.state.entries[id]
	if !ok {
		return nil, nil //nolint:nilnil // nil result means not found
	}
	return &StoredEntry{Entry: *cloneEntry(&entry), CommitSeq: s.state.entryCommitSeq[id]}, nil
}

func (s *MemoryStorage) VisibleEntry(_ context.Context, conversationID ConversationID, id EntryID) (*StoredEntry, error) {
	if err := s.assertOpen(); err != nil {
		return nil, err
	}
	if _, ok := s.state.conversations[conversationID]; !ok {
		return nil, requestError(msgUnknownConversation, conversationID)
	}
	for _, entry := range s.visibleEntries(conversationID, id, id) {
		if entry.ID == id {
			return &StoredEntry{Entry: *cloneEntry(&entry), CommitSeq: s.state.entryCommitSeq[id]}, nil
		}
	}
	return nil, nil //nolint:nilnil // nil result means not found
}

func (s *MemoryStorage) FindLatestHeadMarker(_ context.Context, conversationID ConversationID, atOrBefore *EntryID) (*EntryRecord, error) {
	if err := s.assertOpen(); err != nil {
		return nil, err
	}
	if _, ok := s.state.conversations[conversationID]; !ok {
		return nil, requestError(msgUnknownConversation, conversationID)
	}
	currentID := conversationID
	upperEntryID := ^uint64(0)
	if atOrBefore != nil {
		upperEntryID = uint64(*atOrBefore)
	}
	for {
		ids := s.state.headEntryIDs[currentID]
		index := upperBound(ids, EntryID(upperEntryID)) - 1
		if index >= 0 {
			entry := s.state.entries[ids[index]]
			return cloneEntry(&entry), nil
		}
		conversation := s.state.conversations[currentID]
		if conversation.Parent == nil {
			return nil, nil //nolint:nilnil // nil result means not found
		}
		if uint64(conversation.Parent.At) < upperEntryID {
			upperEntryID = uint64(conversation.Parent.At)
		}
		currentID = conversation.Parent.ConversationID
	}
}

func (s *MemoryStorage) ScanEntries(_ context.Context, query EntryQuery, limit int, cursor *Cursor) (Page[EntryRecord], error) {
	if err := s.assertOpen(); err != nil {
		return Page[EntryRecord]{}, err
	}
	order, after, err := scanStart(query.Order, cursor, Descending)
	if err != nil {
		return Page[EntryRecord]{}, err
	}
	minID := EntryID(0)
	if query.MinEntryID != nil {
		minID = *query.MinEntryID
	}
	maxID := EntryID(^uint64(0))
	if query.MaxEntryID != nil {
		maxID = *query.MaxEntryID
	}
	if after != nil {
		if order == Descending {
			if EntryID(*after) < maxID {
				maxID = EntryID(*after) - 1
			}
		} else if EntryID(*after)+1 > minID {
			minID = EntryID(*after) + 1
		}
	}
	var values []EntryRecord
	if order == Descending {
		entries := s.visibleEntries(query.ConversationID, minID, maxID)
		for i := range entries {
			values = append(values, *cloneEntry(&entries[i]))
			if len(values) > limit {
				break
			}
		}
	} else {
		entries := s.visibleEntriesAscending(query.ConversationID, minID, maxID)
		for i := range entries {
			values = append(values, *cloneEntry(&entries[i]))
			if len(values) > limit {
				break
			}
		}
	}
	return pageOf(values, limit, order, func(entry EntryRecord) EntryID { return entry.ID }), nil
}

func (s *MemoryStorage) visibleEntries(conversationID ConversationID, minEntryID, maxEntryID EntryID) []EntryRecord {
	if _, ok := s.state.conversations[conversationID]; !ok {
		return nil
	}
	var values []EntryRecord
	currentID := conversationID
	upper := maxEntryID
	for {
		ids := s.state.entryIDs[currentID]
		index := upperBound(ids, upper) - 1
		for ; index >= 0; index-- {
			id := ids[index]
			if id < minEntryID {
				break
			}
			values = append(values, s.state.entries[id])
		}
		conversation := s.state.conversations[currentID]
		if conversation.Parent == nil {
			break
		}
		if conversation.Parent.At < upper {
			upper = conversation.Parent.At
		}
		if upper < minEntryID {
			break
		}
		currentID = conversation.Parent.ConversationID
	}
	return values
}

func (s *MemoryStorage) visibleEntriesAscending(conversationID ConversationID, minEntryID, maxEntryID EntryID) []EntryRecord {
	if _, ok := s.state.conversations[conversationID]; !ok {
		return nil
	}
	type segment struct {
		conversationID ConversationID
		upper          EntryID
	}
	var segments []segment
	currentID := conversationID
	upper := maxEntryID
	for {
		segments = append(segments, segment{currentID, upper})
		conversation := s.state.conversations[currentID]
		if conversation.Parent == nil {
			break
		}
		if conversation.Parent.At < upper {
			upper = conversation.Parent.At
		}
		if upper < minEntryID {
			break
		}
		currentID = conversation.Parent.ConversationID
	}
	var values []EntryRecord
	for i := len(segments) - 1; i >= 0; i-- {
		segment := segments[i]
		ids := s.state.entryIDs[segment.conversationID]
		for _, id := range ids[lowerBound(ids, minEntryID):] {
			if id > segment.upper {
				break
			}
			values = append(values, s.state.entries[id])
		}
	}
	return values
}

func (s *MemoryStorage) Task(_ context.Context, id TaskID) (*TaskRecord, error) {
	if err := s.assertOpen(); err != nil {
		return nil, err
	}
	record, ok := s.state.tasks[id]
	if !ok {
		return nil, nil //nolint:nilnil // nil result means not found
	}
	return cloneTask(&record), nil
}

func (s *MemoryStorage) ScanTasks(_ context.Context, query TaskQuery, limit int, cursor *Cursor) (Page[TaskRecord], error) {
	if err := s.assertOpen(); err != nil {
		return Page[TaskRecord]{}, err
	}
	order, after, err := scanStart(query.Order, cursor, Ascending)
	if err != nil {
		return Page[TaskRecord]{}, err
	}
	source := s.state.taskIDs
	if query.Status != nil {
		source = s.state.taskIDsByStatus[*query.Status]
	}
	var values []TaskRecord
	for i := 0; i < len(source); i++ {
		index := i
		if order == Descending {
			index = len(source) - 1 - i
		}
		id := source[index]
		if after != nil && (order == Ascending && ID(id) <= *after || order == Descending && ID(id) >= *after) {
			continue
		}
		record := s.state.tasks[id]
		if query.ConversationID != nil && record.ConversationID != *query.ConversationID {
			continue
		}
		if query.Kind != nil && record.Kind != *query.Kind {
			continue
		}
		if query.AbortRequested != nil && record.AbortRequested != *query.AbortRequested {
			continue
		}
		if query.Background != nil && record.Background != *query.Background {
			continue
		}
		values = append(values, *cloneTask(&record))
		if len(values) > limit {
			break
		}
	}
	return pageOf(values, limit, order, func(record TaskRecord) TaskID { return record.ID }), nil
}

func (s *MemoryStorage) Submission(_ context.Context, id SubmissionID) (*SubmissionRecord, error) {
	if err := s.assertOpen(); err != nil {
		return nil, err
	}
	record, ok := s.state.submissions[id]
	if !ok {
		return nil, nil //nolint:nilnil // nil result means not found
	}
	return cloneSubmission(&record), nil
}

func (s *MemoryStorage) ScanSubmissions(_ context.Context, query SubmissionQuery, limit int, cursor *Cursor) (Page[SubmissionRecord], error) {
	if err := s.assertOpen(); err != nil {
		return Page[SubmissionRecord]{}, err
	}
	order, after, err := scanStart(query.Order, cursor, Ascending)
	if err != nil {
		return Page[SubmissionRecord]{}, err
	}
	source := s.state.submissionIDs
	if query.Status != nil {
		source = s.state.submissionIDsByStatus[*query.Status]
	}
	var values []SubmissionRecord
	for i := 0; i < len(source); i++ {
		index := i
		if order == Descending {
			index = len(source) - 1 - i
		}
		id := source[index]
		if after != nil && (order == Ascending && ID(id) <= *after || order == Descending && ID(id) >= *after) {
			continue
		}
		record := s.state.submissions[id]
		if query.ConversationID != nil && record.ConversationID != *query.ConversationID {
			continue
		}
		values = append(values, *cloneSubmission(&record))
		if len(values) > limit {
			break
		}
	}
	return pageOf(values, limit, order, func(record SubmissionRecord) SubmissionID { return record.ID }), nil
}

func (s *MemoryStorage) SubmissionByRequest(_ context.Context, conversationID ConversationID, requestID string) (*SubmissionRecord, error) {
	if err := s.assertOpen(); err != nil {
		return nil, err
	}
	requests := s.state.submissionIDsByRequest[conversationID]
	if requests == nil {
		return nil, nil //nolint:nilnil // nil result means not found
	}
	id, ok := requests[requestID]
	if !ok {
		return nil, nil //nolint:nilnil // nil result means not found
	}
	record := s.state.submissions[id]
	return cloneSubmission(&record), nil
}

func (s *MemoryStorage) FindDocument(_ context.Context, address DocumentAddress, at DocumentPoint) (*DocumentRecord, error) {
	if err := s.assertOpen(); err != nil {
		return nil, err
	}
	index := s.state.documentAddresses[addressKey(address)]
	if index == nil {
		return nil, nil //nolint:nilnil // nil result means not found
	}
	if at.Current {
		if index.currentID == nil {
			return nil, nil //nolint:nilnil // nil result means not found
		}
		record := s.state.documents[*index.currentID].record
		return cloneDocumentRecord(&record), nil
	}
	for _, id := range index.ids {
		record := s.state.documents[id].record
		if isAliveAt(&record, at) {
			return cloneDocumentRecord(&record), nil
		}
	}
	return nil, nil //nolint:nilnil // nil result means not found
}

func (s *MemoryStorage) Document(_ context.Context, id DocumentID, at DocumentPoint) (*StoredDocument, error) {
	if err := s.assertOpen(); err != nil {
		return nil, err
	}
	stored := s.materializeDocument(id, at)
	if stored == nil {
		return nil, nil //nolint:nilnil // nil result means not found
	}
	return &StoredDocument{
		Record:          *cloneDocumentRecord(&stored.Record),
		Version:         stored.Version,
		Value:           cloneJSONObject(stored.Value),
		DeltasSinceBase: stored.DeltasSinceBase,
	}, nil
}

func (s *MemoryStorage) materializeDocument(id DocumentID, at DocumentPoint) *StoredDocument {
	stored, ok := s.state.documents[id]
	if !ok {
		return nil
	}
	if !at.Current && isCurrentOnly(&stored.record) {
		return nil
	}
	if !isAliveAt(&stored.record, at) {
		return nil
	}
	revisions := stored.revisions
	if !at.Current {
		revisions = nil
		for _, revision := range stored.revisions {
			if revision.seq <= at.Seq {
				revisions = append(revisions, revision)
			}
		}
	}
	if len(revisions) == 0 {
		return nil
	}
	baseIndex := len(revisions) - 1
	for baseIndex >= 0 && revisions[baseIndex].content.Kind != "base" {
		baseIndex--
	}
	if baseIndex < 0 {
		return nil
	}
	base := revisions[baseIndex]
	value := any(cloneJSONObject(base.content.Value))
	for i := baseIndex + 1; i < len(revisions); i++ {
		revision := revisions[i]
		if revision.content.Kind != "delta" || revision.content.Version != base.content.Version {
			return nil
		}
		applied, err := applyOps(value, revision.content.Ops)
		if err != nil {
			return nil
		}
		value = applied
	}
	object, ok := value.(JSONObject)
	if !ok {
		if mapped, ok := value.(map[string]any); ok {
			object = JSONObject(mapped)
		} else {
			return nil
		}
	}
	return &StoredDocument{
		Record:          stored.record,
		Version:         base.content.Version,
		Value:           object,
		DeltasSinceBase: len(revisions) - baseIndex - 1,
	}
}

func (s *MemoryStorage) ScanDocuments(_ context.Context, query DocumentQuery, limit int, cursor *Cursor) (Page[DocumentRecord], error) {
	if err := s.assertOpen(); err != nil {
		return Page[DocumentRecord]{}, err
	}
	order, after, err := scanStart("", cursor, Ascending)
	if err != nil {
		return Page[DocumentRecord]{}, err
	}
	source := s.state.documentIDsByScope[scopeKey(query.Scope)]
	var values []DocumentRecord
	for i := 0; i < len(source); i++ {
		index := i
		if order == Descending {
			index = len(source) - 1 - i
		}
		id := source[index]
		if after != nil && (order == Ascending && ID(id) <= *after || order == Descending && ID(id) >= *after) {
			continue
		}
		record := s.state.documents[id].record
		if query.Kind != "" && record.Kind != query.Kind {
			continue
		}
		if isAliveAt(&record, query.At) {
			values = append(values, *cloneDocumentRecord(&record))
		}
		if len(values) > limit {
			break
		}
	}
	return pageOf(values, limit, order, func(record DocumentRecord) DocumentID { return record.ID }), nil
}

func (s *MemoryStorage) Close(context.Context) error {
	s.closed = true
	return nil
}
