package sessions

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	"github.com/bluespada/ox/internal/protocol"
)

// Tx is one atomic Session commit callback.
type Tx struct {
	ctx           context.Context
	session       *Session
	writes        []StorageWrite
	hasTableWrite bool

	createdConversations map[ConversationID]*ConversationRecord
	tasks                map[TaskID]*TaskRecord
	submissions          map[SubmissionID]*SubmissionRecord
	docs                 map[string]*Document
	docOrder             []*Document
	forkCopies           map[string]*forkCopy
	storageErr           error
}

type forkCopy struct {
	record   DocumentCreate
	source   DocumentCopySource
	acquired bool
}

// Document is a mutable transaction-local document handle.
type Document struct {
	ID         DocumentID
	Definition *DocDefinition
	Address    DocAddress
	Value      JSONObject
	Retired    bool

	record          *DocumentRecord
	create          *DocumentCreate
	original        JSONObject
	storedVersion   int
	deltasSinceBase int
	isNew           bool
}

func newTx(ctx context.Context, session *Session) *Tx {
	return &Tx{
		ctx:                  ctx,
		session:              session,
		createdConversations: map[ConversationID]*ConversationRecord{},
		tasks:                map[TaskID]*TaskRecord{},
		submissions:          map[SubmissionID]*SubmissionRecord{},
		docs:                 map[string]*Document{},
		forkCopies:           map[string]*forkCopy{},
	}
}

// txStorage wraps the session's Storage for one transaction: every read error
// that is not a StorageRequestError is remembered so Session.Commit can fail
// the session once the callback returns.
type txStorage struct {
	tx *Tx
}

func (s txStorage) Commit(ctx context.Context, batches [][]StorageWrite, receive func(int, Seq)) (CommitResult, error) {
	return s.tx.session.storage.Commit(ctx, batches, receive)
}

func (s txStorage) MintID(ctx context.Context) (ID, error) {
	id, err := s.tx.session.storage.MintID(ctx)
	s.tx.recordStorageError(err)
	return id, err
}

func (s txStorage) Conversation(ctx context.Context, id ConversationID) (*ConversationRecord, error) {
	record, err := s.tx.session.storage.Conversation(ctx, id)
	s.tx.recordStorageError(err)
	return record, err
}

func (s txStorage) ScanConversations(ctx context.Context, query ConversationQuery, limit int, cursor *Cursor) (Page[ConversationRecord], error) {
	page, err := s.tx.session.storage.ScanConversations(ctx, query, limit, cursor)
	s.tx.recordStorageError(err)
	return page, err
}

func (s txStorage) Entry(ctx context.Context, id EntryID) (*StoredEntry, error) {
	stored, err := s.tx.session.storage.Entry(ctx, id)
	s.tx.recordStorageError(err)
	return stored, err
}

func (s txStorage) VisibleEntry(ctx context.Context, conversationID ConversationID, id EntryID) (*StoredEntry, error) {
	stored, err := s.tx.session.storage.VisibleEntry(ctx, conversationID, id)
	s.tx.recordStorageError(err)
	return stored, err
}

func (s txStorage) FindLatestHeadMarker(ctx context.Context, conversationID ConversationID, atOrBefore *EntryID) (*EntryRecord, error) {
	record, err := s.tx.session.storage.FindLatestHeadMarker(ctx, conversationID, atOrBefore)
	s.tx.recordStorageError(err)
	return record, err
}

func (s txStorage) ScanEntries(ctx context.Context, query EntryQuery, limit int, cursor *Cursor) (Page[EntryRecord], error) {
	page, err := s.tx.session.storage.ScanEntries(ctx, query, limit, cursor)
	s.tx.recordStorageError(err)
	return page, err
}

func (s txStorage) Task(ctx context.Context, id TaskID) (*TaskRecord, error) {
	record, err := s.tx.session.storage.Task(ctx, id)
	s.tx.recordStorageError(err)
	return record, err
}

func (s txStorage) ScanTasks(ctx context.Context, query TaskQuery, limit int, cursor *Cursor) (Page[TaskRecord], error) {
	page, err := s.tx.session.storage.ScanTasks(ctx, query, limit, cursor)
	s.tx.recordStorageError(err)
	return page, err
}

func (s txStorage) Submission(ctx context.Context, id SubmissionID) (*SubmissionRecord, error) {
	record, err := s.tx.session.storage.Submission(ctx, id)
	s.tx.recordStorageError(err)
	return record, err
}

func (s txStorage) ScanSubmissions(ctx context.Context, query SubmissionQuery, limit int, cursor *Cursor) (Page[SubmissionRecord], error) {
	page, err := s.tx.session.storage.ScanSubmissions(ctx, query, limit, cursor)
	s.tx.recordStorageError(err)
	return page, err
}

func (s txStorage) SubmissionByRequest(ctx context.Context, conversationID ConversationID, requestID string) (*SubmissionRecord, error) {
	record, err := s.tx.session.storage.SubmissionByRequest(ctx, conversationID, requestID)
	s.tx.recordStorageError(err)
	return record, err
}

func (s txStorage) FindDocument(ctx context.Context, address DocumentAddress, at DocumentPoint) (*DocumentRecord, error) {
	record, err := s.tx.session.storage.FindDocument(ctx, address, at)
	s.tx.recordStorageError(err)
	return record, err
}

func (s txStorage) Document(ctx context.Context, id DocumentID, at DocumentPoint) (*StoredDocument, error) {
	stored, err := s.tx.session.storage.Document(ctx, id, at)
	s.tx.recordStorageError(err)
	return stored, err
}

func (s txStorage) ScanDocuments(ctx context.Context, query DocumentQuery, limit int, cursor *Cursor) (Page[DocumentRecord], error) {
	page, err := s.tx.session.storage.ScanDocuments(ctx, query, limit, cursor)
	s.tx.recordStorageError(err)
	return page, err
}

func (s txStorage) Close(ctx context.Context) error { return s.tx.session.storage.Close(ctx) }

func (t *Tx) storage() Storage { return txStorage{tx: t} }

// recordStorageError keeps the first storage read failure a callback hit, so
// Session.Commit can fail the session after the callback returns. A
// StorageRequestError is the request's fault, not storage's, and is not kept.
func (t *Tx) recordStorageError(err error) {
	if err == nil || t.storageErr != nil {
		return
	}
	var request *StorageRequestError
	if errors.As(err, &request) {
		return
	}
	t.storageErr = err
}

func (t *Tx) guardRead(operation string) error {
	if t.hasTableWrite {
		return newError(msgReadAfterWrite, ErrReadAfterWrite, operation)
	}
	return nil
}

func (t *Tx) addTableWrite(write *StorageWrite) {
	t.hasTableWrite = true
	t.writes = append(t.writes, *write)
}

// Conversation returns one committed conversation.
func (t *Tx) Conversation(id ConversationID) (*ConversationRecord, error) {
	if err := t.guardRead("Tx.Conversation"); err != nil {
		return nil, err
	}
	return t.storage().Conversation(t.ctx, id)
}

// Entry returns one committed entry by its global ID.
func (t *Tx) Entry(id EntryID) (*EntryRecord, error) {
	if err := t.guardRead("Tx.Entry"); err != nil {
		return nil, err
	}
	stored, err := t.storage().Entry(t.ctx, id)
	if err != nil || stored == nil {
		return nil, err
	}
	return cloneEntry(&stored.Entry), nil
}

// Task returns one committed task.
func (t *Tx) Task(id TaskID) (*TaskRecord, error) {
	if err := t.guardRead("Tx.Task"); err != nil {
		return nil, err
	}
	if staged, ok := t.tasks[id]; ok {
		return cloneTask(staged), nil
	}
	return t.storage().Task(t.ctx, id)
}

// ScanConversations scans committed conversations.
func (t *Tx) ScanConversations(query ConversationQuery, limit int, cursor *Cursor) (Page[ConversationRecord], error) {
	if err := t.guardRead("Tx.ScanConversations"); err != nil {
		return Page[ConversationRecord]{}, err
	}
	return t.storage().ScanConversations(t.ctx, query, limit, cursor)
}

// ScanEntries scans committed entries visible from a conversation.
func (t *Tx) ScanEntries(query EntryQuery, limit int, cursor *Cursor) (Page[EntryRecord], error) {
	if err := t.guardRead("Tx.ScanEntries"); err != nil {
		return Page[EntryRecord]{}, err
	}
	return t.storage().ScanEntries(t.ctx, query, limit, cursor)
}

// LatestHeadMarker returns the newest visible head marker of a conversation.
func (t *Tx) LatestHeadMarker(conversationID ConversationID) (*EntryRecord, error) {
	if err := t.guardRead("Tx.LatestHeadMarker"); err != nil {
		return nil, err
	}
	return t.storage().FindLatestHeadMarker(t.ctx, conversationID, nil)
}

// LatestEntryID returns the newest entry visible from a conversation.
func (t *Tx) LatestEntryID(conversationID ConversationID) (*EntryID, error) {
	if err := t.guardRead("Tx.LatestEntryID"); err != nil {
		return nil, err
	}
	page, err := t.storage().ScanEntries(t.ctx, EntryQuery{ConversationID: conversationID, Order: Descending}, 1, nil)
	if err != nil {
		return nil, err
	}
	if len(page.Items) == 0 {
		return nil, nil //nolint:nilnil // no marker means the conversation has no head entry
	}
	id := page.Items[0].ID
	return &id, nil
}

// ScanTasks scans committed tasks matching the query.
func (t *Tx) ScanTasks(query TaskQuery, limit int, cursor *Cursor) (Page[TaskRecord], error) {
	if err := t.guardRead("Tx.ScanTasks"); err != nil {
		return Page[TaskRecord]{}, err
	}
	return t.storage().ScanTasks(t.ctx, query, limit, cursor)
}

// Submission returns one committed submission.
func (t *Tx) Submission(id SubmissionID) (*SubmissionRecord, error) {
	if err := t.guardRead("Tx.Submission"); err != nil {
		return nil, err
	}
	if staged, ok := t.submissions[id]; ok {
		return cloneSubmission(staged), nil
	}
	return t.storage().Submission(t.ctx, id)
}

// SubmissionByRequest returns one submission by conversation-scoped request ID.
func (t *Tx) SubmissionByRequest(conversationID ConversationID, requestID string) (*SubmissionRecord, error) {
	if err := t.guardRead("Tx.SubmissionByRequest"); err != nil {
		return nil, err
	}
	return t.storage().SubmissionByRequest(t.ctx, conversationID, requestID)
}

// CreateConversation creates a new conversation with selected ownership.
func (t *Tx) CreateConversation(ownership ConversationOwnership) (*ConversationRecord, error) {
	return t.createConversation(ownership, nil)
}

// CreateRootConversation writes the reserved root conversation.
func (t *Tx) CreateRootConversation() (*ConversationRecord, error) {
	record := ConversationRecord{ID: RootConversationID}
	existing, err := t.storage().Conversation(t.ctx, RootConversationID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, newError(msgIDBelongsToConversation, RootConversationID)
	}
	t.addTableWrite(&StorageWrite{Type: WriteConversation, Conversation: &record})
	cloned := record
	t.createdConversations[record.ID] = &cloned
	return &cloned, nil
}

func (t *Tx) createConversation(ownership ConversationOwnership, parent *ConversationParent) (*ConversationRecord, error) {
	var owner *ConversationOwner
	if ownership.Kind == "task" {
		task, err := t.latestTask(ownership.TaskID)
		if err != nil {
			return nil, err
		}
		if task == nil {
			return nil, newError(msgConversationOwnerNotFound, ownership.TaskID)
		}
		if task.State.Status == TaskTerminal || task.State.Status == TaskCompleting {
			return nil, newError(msgConversationOwnerIs, ownership.TaskID, task.State.Status)
		}
		if task.AbortRequested {
			return nil, newError(msgConversationOwnerAbort, ownership.TaskID)
		}
		owner = &ConversationOwner{ConversationID: task.ConversationID, TaskID: ownership.TaskID}
	} else if ownership.Kind != "ownerless" && ownership.Kind != "" {
		return nil, newError(msgUnknownConversationOwnership, ownership.Kind)
	}
	idValue, err := t.storage().MintID(t.ctx)
	if err != nil {
		return nil, err
	}
	record := ConversationRecord{ID: ConversationID(idValue), Parent: parent, Owner: owner}
	t.addTableWrite(&StorageWrite{Type: WriteConversation, Conversation: &record})
	cloned := cloneConversation(record)
	t.createdConversations[record.ID] = &cloned
	return &cloned, nil
}

// ForkConversation creates a history fork at one concrete visible entry.
func (t *Tx) ForkConversation(parentConversationID ConversationID, at EntryID, ownership ConversationOwnership) (*ConversationRecord, error) {
	parent, err := t.storage().Conversation(t.ctx, parentConversationID)
	if err != nil {
		return nil, err
	}
	if parent == nil {
		return nil, requestError(msgUnknownConversation, parentConversationID)
	}
	entry, err := t.storage().VisibleEntry(t.ctx, parentConversationID, at)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, newError(msgEntryNotVisible, at, parentConversationID)
	}
	child, err := t.createConversation(ownership, &ConversationParent{ConversationID: parentConversationID, At: at})
	if err != nil {
		return nil, err
	}
	if err := t.prepareForkCopies(entry.Entry.ConversationID, parentConversationID, entry.CommitSeq, child.ID); err != nil {
		return nil, err
	}
	return child, nil
}

func (t *Tx) prepareForkCopies(entryConversationID, parentConversationID ConversationID, entryCommitSeq Seq, childConversationID ConversationID) error {
	copied := map[string]bool{}
	copyFrom := func(scopeConversationID ConversationID, at DocumentPoint, policy string) error {
		var cursor *Cursor
		for {
			query := DocumentQuery{
				Scope: DocumentScope{Kind: "conversation", ConversationID: &scopeConversationID},
				At:    at,
			}
			page, err := t.storage().ScanDocuments(t.ctx, query, 256, cursor)
			if err != nil {
				return err
			}
			for _, source := range page.Items {
				if source.Scope.Kind != "conversation" || source.Fork != policy {
					continue
				}
				key := addressKey(source.Address())
				if copied[key] {
					return newError(msgForkMultipleDocuments, source.Kind)
				}
				copied[key] = true
				documentIDValue, err := t.storage().MintID(t.ctx)
				if err != nil {
					return err
				}
				record := DocumentCreate{
					ID:      DocumentID(documentIDValue),
					Kind:    source.Kind,
					Key:     source.Key,
					Scope:   DocumentScope{Kind: "conversation", ConversationID: &childConversationID},
					History: source.History,
					Fork:    source.Fork,
				}
				t.forkCopies[addressKey(recordAddress(&record))] = &forkCopy{
					record: record,
					source: DocumentCopySource{ID: source.ID, At: at},
				}
			}
			if page.Next == nil {
				break
			}
			cursor = page.Next
		}
		return nil
	}
	if err := copyFrom(entryConversationID, DocumentPointAt(entryCommitSeq), "asOf"); err != nil {
		return err
	}
	return copyFrom(parentConversationID, CurrentDocumentPoint(), "current")
}

func (t *Tx) requireConversation(id ConversationID) error {
	if _, ok := t.createdConversations[id]; ok {
		return nil
	}
	conversation, err := t.storage().Conversation(t.ctx, id)
	if err != nil {
		return err
	}
	if conversation == nil {
		return requestError(msgUnknownConversation, id)
	}
	return nil
}

// latestTask is the transaction's latest candidate task, falling back to
// committed state without applying the public ReadAfterWrite rule.
func (t *Tx) latestTask(id TaskID) (*TaskRecord, error) {
	if staged, ok := t.tasks[id]; ok {
		return cloneTask(staged), nil
	}
	return t.storage().Task(t.ctx, id)
}

// AppendEntry appends one immutable entry to a conversation.
func (t *Tx) AppendEntry(conversationID ConversationID, draft *EntryDraft) (*EntryRecord, error) {
	if draft.Kind == "" {
		return nil, newError(msgEntryKindRequired)
	}
	if err := t.requireConversation(conversationID); err != nil {
		return nil, err
	}
	idValue, err := t.storage().MintID(t.ctx)
	if err != nil {
		return nil, err
	}
	id := EntryID(idValue)
	record := EntryRecord{
		ID:             id,
		ConversationID: conversationID,
		Kind:           draft.Kind,
		Model:          cloneMessages(draft.Model),
		Data:           cloneRaw(draft.Data),
		Head:           cloneEntryID(draft.Head),
		Edits:          cloneEdits(draft.Edits),
	}
	if draft.HeadSelf {
		head := id
		record.Head = &head
	}
	t.addTableWrite(&StorageWrite{Type: WriteEntry, Entry: &record})
	return &record, nil
}

func recordAddress(record *DocumentCreate) DocumentAddress {
	return DocumentAddress{Kind: record.Kind, Scope: record.Scope, Key: record.Key}
}

func cloneEdits(edits []ContextEdit) []ContextEdit {
	if edits == nil {
		return nil
	}
	out := make([]ContextEdit, len(edits))
	for i, edit := range edits {
		out[i] = ContextEdit{Target: edit.Target, Action: edit.Action, Messages: cloneMessages(edit.Messages)}
	}
	return out
}

// CreateTask creates a durable task in the transaction's conversation scope.
func (t *Tx) CreateTask(spec TaskSpec, options TaskOptions) (TaskID, error) {
	if spec.Kind == "" || spec.Version < 1 {
		return 0, newError(msgTaskKindVersionRequired)
	}
	var owner *TaskID
	var conversationID ConversationID
	switch options.Ownership.Kind {
	case "task":
		ownerTask, err := t.latestTask(options.Ownership.TaskID)
		if err != nil {
			return 0, err
		}
		if ownerTask == nil {
			return 0, newError(msgTaskOwnerNotFound, options.Ownership.TaskID)
		}
		if ownerTask.State.Status == TaskTerminal || ownerTask.State.Status == TaskCompleting {
			return 0, newError(msgTaskOwnerIs, options.Ownership.TaskID, ownerTask.State.Status)
		}
		if ownerTask.AbortRequested {
			return 0, newError(msgTaskOwnerAbort, options.Ownership.TaskID)
		}
		if options.Background {
			return 0, newError(msgChildTaskBackground)
		}
		if options.ConversationID != nil && *options.ConversationID != ownerTask.ConversationID {
			return 0, newError(msgChildTaskConversation, ownerTask.ConversationID)
		}
		conversationID = ownerTask.ConversationID
		id := options.Ownership.TaskID
		owner = &id
	case "ownerless", "":
		if options.ConversationID == nil {
			return 0, newError(msgCreateTaskConversation)
		}
		conversationID = *options.ConversationID
	default:
		return 0, newError(msgUnknownTaskOwnership, options.Ownership.Kind)
	}
	if err := t.requireConversation(conversationID); err != nil {
		return 0, err
	}
	idValue, err := t.storage().MintID(t.ctx)
	if err != nil {
		return 0, err
	}
	id := TaskID(idValue)
	record := TaskRecord{
		ID:               id,
		ConversationID:   conversationID,
		Kind:             spec.Kind,
		Version:          spec.Version,
		Input:            cloneRaw(spec.Input),
		Owner:            owner,
		Background:       options.Background,
		AbandonOnRestart: options.AbandonOnRestart,
		State:            TaskState{Status: TaskPending, Checkpoint: cloneRaw(spec.Checkpoint)},
	}
	t.tasks[id] = &record
	return id, nil
}

// CreateSubmission creates one raw submission record with a fresh ID.
func (t *Tx) CreateSubmission(create *SubmissionCreate) (*SubmissionRecord, error) {
	if err := t.requireConversation(create.ConversationID); err != nil {
		return nil, err
	}
	idValue, err := t.storage().MintID(t.ctx)
	if err != nil {
		return nil, err
	}
	id := SubmissionID(idValue)
	record := SubmissionRecord{
		Trace:          cloneRaw(create.Trace),
		ID:             id,
		ConversationID: create.ConversationID,
		RequestID:      create.RequestID,
		Notify:         cloneSubmissionNotify(create.Notify),
		Type:           create.Type,
		Status:         create.Status,
		Entry:          cloneEntryID(create.Entry),
		Answer:         cloneEntryID(create.Answer),
		Reason:         create.Reason,
		Detail:         cloneRaw(create.Detail),
	}
	t.submissions[id] = &record
	return cloneSubmission(&record), nil
}

func cloneSubmissionNotify(notify *SubmissionNotify) *SubmissionNotify {
	if notify == nil {
		return nil
	}
	value := *notify
	return &value
}

func (t *Tx) currentSubmission(id SubmissionID) (*SubmissionRecord, error) {
	if staged, ok := t.submissions[id]; ok {
		return cloneSubmission(staged), nil
	}
	committed, err := t.storage().Submission(t.ctx, id)
	if err != nil {
		return nil, err
	}
	if committed == nil {
		return nil, newError(msgSubmissionNotFound, id)
	}
	return committed, nil
}

func submissionSettled(record *SubmissionRecord) bool {
	return record.Status == "done" || record.Status == "unanswered"
}

// SetTask replaces one task record in this transaction. Tasks change their own
// state through it; a live replacement keeps memos staged earlier.
func (t *Tx) SetTask(record *TaskRecord) error {
	copied := *record
	record = &copied
	if record.ID == 0 || record.Kind == "" || record.Version < 1 {
		return newError(msgTaskIdentityRequired)
	}
	if record.State.Status == "" {
		return newError(msgTaskStatusRequired, record.ID)
	}
	t.hasTableWrite = true
	if candidate, ok := t.tasks[record.ID]; ok {
		if candidate.State.Status == TaskTerminal {
			return newError(msgTaskTerminalCandidate, record.ID)
		}
		if candidate.ConversationID != record.ConversationID {
			return newError(msgTaskConversationChange, record.ID)
		}
		status := record.State.Status
		if candidate.Memos != nil && status != TaskTerminal && status != TaskCompleting {
			memos := make(map[string]json.RawMessage, len(candidate.Memos)+len(record.Memos))
			for key, value := range candidate.Memos {
				memos[key] = cloneRaw(value)
			}
			for key, value := range record.Memos {
				memos[key] = cloneRaw(value)
			}
			record.Memos = memos
		}
	}
	now := t.session.now().UnixMilli()
	if record.StartedAt == nil && record.State.Status == TaskRunning {
		record.StartedAt = &now
	}
	if record.StartedAt == nil {
		if committed, err := t.latestTask(record.ID); err == nil && committed != nil {
			record.StartedAt = committed.StartedAt
		}
	}
	if record.EndedAt == nil && record.State.Status == TaskTerminal {
		record.EndedAt = &now
	}
	t.tasks[record.ID] = cloneTask(record)
	return nil
}

// SettleSubmission settles a queued or placed submission.
func (t *Tx) SettleSubmission(id SubmissionID, settlement SubmissionSettlement) error {
	t.hasTableWrite = true
	current, err := t.currentSubmission(id)
	if err != nil {
		return err
	}
	if submissionSettled(current) {
		return nil
	}
	if settlement.Status == "done" && current.Status != "placed" {
		return newError(msgSubmissionNotPlaced, id)
	}
	next := *current
	next.Status = settlement.Status
	if settlement.Status == "done" {
		answer := settlement.Answer
		next.Answer = &answer
	} else {
		next.Reason = settlement.Reason
		next.Detail = cloneRaw(settlement.Detail)
	}
	t.submissions[id] = &next
	return nil
}

// PlaceSubmission places a queued submission at one entry.
func (t *Tx) PlaceSubmission(id SubmissionID, entry EntryID) error {
	t.hasTableWrite = true
	current, err := t.currentSubmission(id)
	if err != nil {
		return err
	}
	if current.Status != "queued" {
		return newError(msgSubmissionNotQueued, id)
	}
	next := *current
	if current.Type == "input" {
		next.Status = "placed"
	} else {
		next.Status = "done"
	}
	entryValue := entry
	next.Entry = &entryValue
	t.submissions[id] = &next
	return nil
}

// Signal delivers one value to a task memo.
func (t *Tx) Signal(taskID TaskID, name string, version int, key string, value json.RawMessage) (string, error) {
	if name == "" || key == "" {
		return "invalid", newError(msgSignalNameKeyRequired)
	}
	current, err := t.Task(taskID)
	if err != nil {
		return "", err
	}
	if current == nil {
		return "not_found", nil
	}
	if current.State.Status == TaskTerminal || current.State.Status == TaskCompleting || current.AbortRequested {
		return "closed", nil
	}
	memoKey := string(protocol.TopicTaskSignal) + "." + name + "/" + key
	if current.Memos != nil {
		if _, exists := current.Memos[memoKey]; exists {
			return "duplicate", nil
		}
	}
	if current.Memos == nil {
		current.Memos = map[string]json.RawMessage{}
	}
	valueCopy := cloneRaw(value)
	memo, err := json.Marshal(protocol.TaskSignalPayload{
		Name:    name,
		Version: version,
		Key:     key,
		Value:   valueCopy,
	})
	if err != nil {
		return "invalid", err
	}
	current.Memos[memoKey] = memo
	t.tasks[taskID] = current
	return "delivered", nil
}

// SessionDoc acquires a session-scoped document (key selects a family member).
func (t *Tx) SessionDoc(def *DocDefinition, key string, seed any) (*Document, error) {
	if def.Scope != "session" {
		return nil, newError(msgDocNotSessionScoped, def.Kind)
	}
	address, err := def.Address(nil, nil, key)
	if err != nil {
		return nil, err
	}
	return t.acquireDocument(def, address, seed)
}

// ConversationDoc acquires a conversation-scoped document.
func (t *Tx) ConversationDoc(def *DocDefinition, conversationID ConversationID, key string, seed any) (*Document, error) {
	if def.Scope != "conversation" {
		return nil, newError(msgDocNotConversationScoped, def.Kind)
	}
	address, err := def.Address(&conversationID, nil, key)
	if err != nil {
		return nil, err
	}
	return t.acquireDocument(def, address, seed)
}

// TaskDoc acquires a task-scoped document.
func (t *Tx) TaskDoc(def *DocDefinition, taskID TaskID, key string, seed any) (*Document, error) {
	if def.Scope != "task" {
		return nil, newError(msgDocNotTaskScoped, def.Kind)
	}
	address, err := def.Address(nil, &taskID, key)
	if err != nil {
		return nil, err
	}
	return t.acquireDocument(def, address, seed)
}

func (t *Tx) acquireDocument(def *DocDefinition, address DocAddress, seed any) (*Document, error) {
	if err := def.Validate(); err != nil {
		return nil, err
	}
	key := addressKey(address.documentAddress())
	if existing, ok := t.docs[key]; ok {
		if existing.Definition.Kind != def.Kind || existing.Definition.Version != def.Version {
			return nil, newError(msgDocAlreadyAcquired, def.Kind)
		}
		return existing, nil
	}
	if pending, ok := t.forkCopies[key]; ok && !pending.acquired {
		stored, err := t.storage().Document(t.ctx, pending.source.ID, pending.source.At)
		if err != nil {
			return nil, err
		}
		if stored == nil {
			return nil, newError(msgForkSourceCannotRead, pending.source.ID)
		}
		value, _, err := def.materialize(stored)
		if err != nil {
			return nil, err
		}
		pending.acquired = true
		record := pending.record
		handle := &Document{
			ID:            record.ID,
			Definition:    def,
			Address:       address,
			Value:         value,
			original:      cloneJSONObject(value),
			isNew:         true,
			create:        &record,
			storedVersion: def.Version,
		}
		t.docs[key] = handle
		t.docOrder = append(t.docOrder, handle)
		return handle, nil
	}
	record, err := t.storage().FindDocument(t.ctx, address.documentAddress(), CurrentDocumentPoint())
	if err != nil {
		return nil, err
	}
	handle := &Document{Definition: def, Address: address}
	if record == nil {
		if def.Initial == nil {
			return nil, newError(msgDocNoInitial, def.Kind)
		}
		initial, err := def.Initial(seed)
		if err != nil {
			return nil, err
		}
		idValue, err := t.storage().MintID(t.ctx)
		if err != nil {
			return nil, err
		}
		handle.ID = DocumentID(idValue)
		handle.Value = cloneJSONObject(initial)
		handle.original = cloneJSONObject(initial)
		handle.isNew = true
		create := def.create(handle.ID, address)
		handle.create = &create
	} else {
		stored, err := t.storage().Document(t.ctx, record.ID, CurrentDocumentPoint())
		if err != nil {
			return nil, err
		}
		if stored == nil {
			return nil, newError(msgDocDisappeared, record.ID)
		}
		value, storedVersion, err := def.materialize(stored)
		if err != nil {
			return nil, err
		}
		handle.ID = record.ID
		handle.record = record
		handle.Value = value
		handle.original = cloneJSONObject(value)
		handle.storedVersion = storedVersion
		handle.deltasSinceBase = stored.DeltasSinceBase
	}
	t.docs[key] = handle
	t.docOrder = append(t.docOrder, handle)
	return handle, nil
}

// RetireDoc returns a document handle so it can be retired in this commit.
func (t *Tx) RetireDoc(handle *Document) {
	if handle != nil {
		handle.Retired = true
	}
}

// finalize appends staged task, submission and document writes in deterministic order.
func (t *Tx) finalize() error {
	taskIDs := make([]TaskID, 0, len(t.tasks))
	for id := range t.tasks {
		taskIDs = append(taskIDs, id)
	}
	sort.Slice(taskIDs, func(i, j int) bool { return taskIDs[i] < taskIDs[j] })
	terminalTasks := map[TaskID]bool{}
	for _, id := range taskIDs {
		record := cloneTask(t.tasks[id])
		if record.State.Status == TaskTerminal {
			terminalTasks[id] = true
		}
		t.writes = append(t.writes, StorageWrite{Type: WriteTask, Task: record})
	}
	if len(terminalTasks) > 0 {
		retiring := map[DocumentID]bool{}
		for _, handle := range t.docOrder {
			if handle.Address.Scope.Kind != "task" || handle.Address.Scope.TaskID == nil {
				continue
			}
			if terminalTasks[*handle.Address.Scope.TaskID] {
				handle.Retired = true
				retiring[handle.ID] = true
			}
		}
		for taskID := range terminalTasks {
			var cursor *Cursor
			for {
				page, err := t.storage().ScanDocuments(t.ctx, DocumentQuery{
					Scope: DocumentScope{Kind: "task", TaskID: &taskID},
					At:    CurrentDocumentPoint(),
				}, 256, cursor)
				if err != nil {
					return err
				}
				for _, record := range page.Items {
					if retiring[record.ID] {
						continue
					}
					retiring[record.ID] = true
					t.writes = append(t.writes, StorageWrite{Type: WriteDocumentRetire, ID: record.ID})
				}
				if page.Next == nil {
					break
				}
				cursor = page.Next
			}
		}
	}
	submissionIDs := make([]SubmissionID, 0, len(t.submissions))
	for id := range t.submissions {
		submissionIDs = append(submissionIDs, id)
	}
	sort.Slice(submissionIDs, func(i, j int) bool { return submissionIDs[i] < submissionIDs[j] })
	for _, id := range submissionIDs {
		t.writes = append(t.writes, StorageWrite{Type: WriteSubmission, Submission: cloneSubmission(t.submissions[id])})
	}
	copyKeys := make([]string, 0, len(t.forkCopies))
	for key := range t.forkCopies {
		copyKeys = append(copyKeys, key)
	}
	sort.Strings(copyKeys)
	for _, key := range copyKeys {
		pending := t.forkCopies[key]
		if pending.acquired {
			continue
		}
		record := pending.record
		source := pending.source
		t.writes = append(t.writes, StorageWrite{Type: WriteDocumentCopy, Record: &record, Source: &source})
	}
	for _, document := range t.docOrder {
		if document.isNew {
			value := cloneJSONObject(document.Value)
			content := DocumentContent{Version: document.Definition.Version, Kind: "base", Value: value}
			record := *document.create
			t.writes = append(t.writes, StorageWrite{Type: WriteDocumentCreate, Record: &record, Content: &content})
			if document.Retired {
				t.writes = append(t.writes, StorageWrite{Type: WriteDocumentRetire, ID: document.ID})
			}
			continue
		}
		if document.Retired {
			t.writes = append(t.writes, StorageWrite{Type: WriteDocumentRetire, ID: document.ID})
			continue
		}
		ops := diffJSONOps(document.original, document.Value)
		versionChanged := document.storedVersion != document.Definition.Version
		checkpoint := versionChanged
		if !checkpoint && document.Definition.CheckpointWhen != nil {
			checkpoint = document.Definition.CheckpointWhen(document.Value, ops, CheckpointInfo{DeltasSinceBase: document.deltasSinceBase})
		}
		if checkpoint {
			value := cloneJSONObject(document.Value)
			content := DocumentContent{Version: document.Definition.Version, Kind: "base", Value: value}
			t.writes = append(t.writes, StorageWrite{Type: WriteDocumentChange, ID: document.ID, Content: &content})
		} else if len(ops) > 0 {
			content := DocumentContent{Version: document.Definition.Version, Kind: "delta", Ops: ops}
			t.writes = append(t.writes, StorageWrite{Type: WriteDocumentChange, ID: document.ID, Content: &content})
		}
	}
	return nil
}

func (t *Tx) discard() {
	t.docs = map[string]*Document{}
	t.docOrder = nil
}
