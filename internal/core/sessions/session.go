package sessions

import (
	"context"
	"time"
)

// CommitPublication is one stored commit, published in line order.
type CommitPublication struct {
	Seq    Seq
	Writes []StorageWrite
}

// DocAdvance is one committed change of one document incarnation.
type DocAdvance struct {
	Record  DocumentRecord
	Value   JSONObject
	Ops     []Op
	Retired bool
	Version int
}

// DocEnd ends a document observer.
type DocEnd struct {
	Closed bool
	Err    error
}

// DocObserver observes one document address across commits.
type DocObserver interface {
	Advance(*DocAdvance)
	End(DocEnd)
}

// DocObservation is the value at attachment and a way to detach the observer.
type DocObservation struct {
	Value  JSONObject
	detach func()
}

// Detach stops future observer calls. It is idempotent.
func (o *DocObservation) Detach() {
	if o != nil && o.detach != nil {
		o.detach()
	}
}

type docObserverEntry struct {
	addressKey string
	observer   DocObserver
}

type pendingBatch struct {
	writes  []StorageWrite
	retired map[DocumentID]retiredDocument
	done    chan error
}

const maxCommitGroup = 256

// SessionOptions configures a session kernel.
type SessionOptions struct {
	Now func() time.Time
}

// Session serializes mutations on one line, groups their storage commits and
// publishes them in line order.
type Session struct {
	storage Storage
	lineMu  spinLock
	stateMu spinLock

	closed bool
	failed error
	now    func() time.Time

	observers         map[int]func(CommitPublication)
	nextObserverID    int
	docObservers      map[int]docObserverEntry
	nextDocObserverID int
	closeListeners    map[int]func()
	nextListenerID    int

	pending    chan *pendingBatch
	writerDone chan struct{}
}

// NewSession opens a session kernel over one storage backend.
func NewSession(storage Storage, options SessionOptions) *Session {
	now := options.Now
	if now == nil {
		now = time.Now
	}
	session := &Session{
		storage:        storage,
		now:            now,
		observers:      map[int]func(CommitPublication){},
		docObservers:   map[int]docObserverEntry{},
		closeListeners: map[int]func(){},
		pending:        make(chan *pendingBatch, maxCommitGroup),
		writerDone:     make(chan struct{}),
	}
	go session.writerLoop()
	sessionLog.Debugf("kernel init")
	return session
}

// Storage returns the underlying storage backend.
func (s *Session) Storage() Storage { return s.storage }

// Commit runs one atomic transaction on the session mutation line. Concurrent
// commits admitted while a storage call runs are sent in one Commit call.
func (s *Session) Commit(ctx context.Context, change func(*Tx) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.lineMu.Lock()
	s.stateMu.Lock()
	if s.closed {
		s.stateMu.Unlock()
		s.lineMu.Unlock()
		return ErrClosed
	}
	if s.failed != nil {
		failed := s.failed
		s.stateMu.Unlock()
		s.lineMu.Unlock()
		return newError(msgSessionFailed, ErrSessionFailed, failed)
	}
	s.stateMu.Unlock()
	tx := newTx(ctx, s)
	if err := change(tx); err != nil {
		tx.discard()
		s.lineMu.Unlock()
		if tx.storageErr != nil {
			s.fail(tx.storageErr, nil)
		}
		return err
	}
	if tx.storageErr != nil {
		tx.discard()
		s.lineMu.Unlock()
		s.fail(tx.storageErr, nil)
		return tx.storageErr
	}
	if err := tx.finalize(); err != nil {
		tx.discard()
		s.lineMu.Unlock()
		return err
	}
	if tx.storageErr != nil {
		tx.discard()
		s.lineMu.Unlock()
		s.fail(tx.storageErr, nil)
		return tx.storageErr
	}
	if len(tx.writes) == 0 {
		s.lineMu.Unlock()
		return nil
	}
	batch := make([]StorageWrite, len(tx.writes))
	copy(batch, tx.writes)
	retired, err := s.captureRetired(ctx, batch)
	if err != nil {
		tx.discard()
		s.lineMu.Unlock()
		return err
	}
	pending := &pendingBatch{writes: batch, retired: retired, done: make(chan error, 1)}
	s.pending <- pending
	// Wait for the batch to be stored and published before the next callback
	// runs, so no callback reads state older than writes already admitted: a
	// read-modify-write of a document sees every earlier commit's value.
	err = <-pending.done
	s.lineMu.Unlock()
	return err
}

func (s *Session) writerLoop() {
	defer close(s.writerDone)
	for {
		first, ok := <-s.pending
		if !ok {
			return
		}
		batchGroup := []*pendingBatch{first}
		groupHasDocument := writesHaveDocument(first.writes)
		for len(batchGroup) < maxCommitGroup {
			select {
			case next, ok := <-s.pending:
				if !ok {
					s.flush(batchGroup)
					return
				}
				nextHasDocument := writesHaveDocument(next.writes)
				if groupHasDocument && nextHasDocument {
					// Document observers must see each commit's own state, so
					// never group two document-writing commits together.
					s.flush(batchGroup)
					batchGroup = []*pendingBatch{next}
					groupHasDocument = nextHasDocument
					continue
				}
				batchGroup = append(batchGroup, next)
				groupHasDocument = groupHasDocument || nextHasDocument
			default:
				goto flush
			}
		}
	flush:
		s.flush(batchGroup)
	}
}

func writesHaveDocument(writes []StorageWrite) bool {
	for _, write := range writes {
		switch write.Type {
		case WriteDocumentCreate, WriteDocumentCopy, WriteDocumentChange, WriteDocumentRetire:
			return true
		}
	}
	return false
}

func (s *Session) flush(batches []*pendingBatch) {
	storageBatches := make([][]StorageWrite, len(batches))
	for i, batch := range batches {
		storageBatches[i] = batch.writes
	}
	seqs := make([]Seq, len(batches))
	result, err := s.storage.Commit(context.Background(), storageBatches, func(index int, seq Seq) {
		seqs[index] = seq
	})
	if err != nil {
		s.fail(err, batches)
		return
	}
	stored := result.Stored
	if stored > len(batches) {
		stored = len(batches)
	}
	for i := 0; i < stored; i++ {
		batch := batches[i]
		s.publish(batch, seqs[i])
		batch.done <- nil
	}
	if result.Refused != nil {
		s.fail(result.Refused, batches[stored:])
		return
	}
	for i := stored; i < len(batches); i++ {
		batches[i].done <- nil
	}
}

func (s *Session) publish(batch *pendingBatch, seq Seq) {
	s.publishDocChanges(context.Background(), batch.writes, batch.retired)
	s.stateMu.Lock()
	observers := make([]func(CommitPublication), 0, len(s.observers))
	for _, observer := range s.observers {
		observers = append(observers, observer)
	}
	s.stateMu.Unlock()
	publication := CommitPublication{Seq: seq, Writes: batch.writes}
	for _, observer := range observers {
		observer(publication)
	}
}

func (s *Session) fail(err error, batches []*pendingBatch) {
	s.stateMu.Lock()
	first := s.failed == nil
	if first {
		s.failed = err
	}
	s.stateMu.Unlock()
	wrapped := newError(msgSessionFailed, ErrSessionFailed, err)
	for _, batch := range batches {
		batch.done <- wrapped
	}
	if first {
		s.notifyClose(err)
	}
}

type retiredDocument struct {
	record  DocumentRecord
	value   JSONObject
	version int
}

func (s *Session) captureRetired(ctx context.Context, writes []StorageWrite) (map[DocumentID]retiredDocument, error) {
	retired := map[DocumentID]retiredDocument{}
	for _, write := range writes {
		if write.Type != WriteDocumentRetire {
			continue
		}
		stored, err := s.storage.Document(ctx, write.ID, CurrentDocumentPoint())
		if err != nil {
			return nil, err
		}
		if stored != nil {
			retired[write.ID] = retiredDocument{record: stored.Record, value: cloneJSONObject(stored.Value), version: stored.Version}
		}
	}
	return retired, nil
}

func (s *Session) publishDocChanges(ctx context.Context, writes []StorageWrite, retired map[DocumentID]retiredDocument) {
	s.stateMu.Lock()
	observerCount := len(s.docObservers)
	s.stateMu.Unlock()
	if observerCount == 0 {
		return
	}
	type change struct {
		addressKey string
		advance    DocAdvance
	}
	var changes []change
	for _, write := range writes {
		switch write.Type {
		case WriteDocumentCreate, WriteDocumentCopy:
			if write.Record == nil {
				continue
			}
			stored, err := s.storage.Document(ctx, write.Record.ID, CurrentDocumentPoint())
			if err != nil || stored == nil {
				continue
			}
			changes = append(changes, change{
				addressKey: addressKey(stored.Record.Address()),
				advance:    DocAdvance{Record: stored.Record, Value: cloneJSONObject(stored.Value), Version: stored.Version},
			})
		case WriteDocumentChange:
			stored, err := s.storage.Document(ctx, write.ID, CurrentDocumentPoint())
			if err != nil || stored == nil {
				continue
			}
			var ops []Op
			if write.Content != nil && write.Content.Kind == "delta" {
				ops = cloneOps(write.Content.Ops)
			}
			changes = append(changes, change{
				addressKey: addressKey(stored.Record.Address()),
				advance:    DocAdvance{Record: stored.Record, Value: cloneJSONObject(stored.Value), Ops: ops, Version: stored.Version},
			})
		case WriteDocumentRetire:
			previous, ok := retired[write.ID]
			if !ok {
				continue
			}
			changes = append(changes, change{
				addressKey: addressKey(previous.record.Address()),
				advance:    DocAdvance{Record: previous.record, Value: previous.value, Retired: true, Version: previous.version},
			})
		}
	}
	s.stateMu.Lock()
	observers := make([]docObserverEntry, 0, len(s.docObservers))
	for _, entry := range s.docObservers {
		observers = append(observers, entry)
	}
	s.stateMu.Unlock()
	for i := range changes {
		for j := range observers {
			if observers[j].addressKey == changes[i].addressKey {
				observers[j].observer.Advance(&changes[i].advance)
			}
		}
	}
}

// ObserveDoc attaches a document observer atomically and returns the current value.
func (s *Session) ObserveDoc(ctx context.Context, def *DocDefinition, address DocAddress, observer DocObserver) (*DocObservation, error) {
	if err := def.Validate(); err != nil {
		return nil, err
	}
	s.lineMu.Lock()
	defer s.lineMu.Unlock()
	s.stateMu.Lock()
	if s.closed {
		s.stateMu.Unlock()
		return nil, ErrClosed
	}
	if s.failed != nil {
		failed := s.failed
		s.stateMu.Unlock()
		return nil, newError(msgSessionFailed, ErrSessionFailed, failed)
	}
	s.stateMu.Unlock()
	record, err := s.storage.FindDocument(ctx, address.documentAddress(), CurrentDocumentPoint())
	if err != nil {
		return nil, err
	}
	var value JSONObject
	if record != nil {
		stored, err := s.storage.Document(ctx, record.ID, CurrentDocumentPoint())
		if err != nil {
			return nil, err
		}
		value, _, err = def.materialize(stored)
		if err != nil {
			return nil, err
		}
	}
	s.stateMu.Lock()
	id := s.nextDocObserverID
	s.nextDocObserverID++
	s.docObservers[id] = docObserverEntry{addressKey: addressKey(address.documentAddress()), observer: observer}
	s.stateMu.Unlock()
	observation := &DocObservation{Value: cloneJSONObject(value), detach: func() {
		s.stateMu.Lock()
		delete(s.docObservers, id)
		s.stateMu.Unlock()
	}}
	return observation, nil
}

// Close seals admission, drains admitted commits and closes storage.
func (s *Session) Close(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.lineMu.Lock()
	s.stateMu.Lock()
	if s.closed {
		s.stateMu.Unlock()
		s.lineMu.Unlock()
		return nil
	}
	s.closed = true
	s.stateMu.Unlock()
	close(s.pending)
	s.lineMu.Unlock()
	<-s.writerDone
	s.stateMu.Lock()
	failed := s.failed
	s.stateMu.Unlock()
	s.notifyClose(failed)
	sessionLog.Infof("kernel close")
	return s.storage.Close(ctx)
}

func (s *Session) notifyClose(err error) {
	s.stateMu.Lock()
	listeners := make([]func(), 0, len(s.closeListeners))
	for _, listener := range s.closeListeners {
		listeners = append(listeners, listener)
	}
	docObservers := make([]DocObserver, 0, len(s.docObservers))
	for _, entry := range s.docObservers {
		docObservers = append(docObservers, entry.observer)
	}
	s.docObservers = map[int]docObserverEntry{}
	s.closeListeners = map[int]func(){}
	s.stateMu.Unlock()
	for _, listener := range listeners {
		listener()
	}
	for _, observer := range docObservers {
		observer.End(DocEnd{Closed: err == nil, Err: err})
	}
}

// ObserveCommits attaches a stored-commit observer. The returned function detaches it.
func (s *Session) ObserveCommits(observer func(CommitPublication)) func() {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	id := s.nextObserverID
	s.nextObserverID++
	s.observers[id] = observer
	return func() {
		s.stateMu.Lock()
		delete(s.observers, id)
		s.stateMu.Unlock()
	}
}

// SubscribeClose attaches a close listener. The returned function detaches it.
func (s *Session) SubscribeClose(listener func()) func() {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	id := s.nextListenerID
	s.nextListenerID++
	s.closeListeners[id] = listener
	return func() {
		s.stateMu.Lock()
		delete(s.closeListeners, id)
		s.stateMu.Unlock()
	}
}

// Closed reports whether the session has closed.
func (s *Session) Closed() bool {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.closed
}

// Failed returns the error that failed the session, if any.
func (s *Session) Failed() error {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.failed
}

// Snapshot reads and migrates one committed document.
func (s *Session) Snapshot(ctx context.Context, def *DocDefinition, address DocAddress) (JSONObject, error) {
	if err := def.Validate(); err != nil {
		return nil, err
	}
	record, err := s.storage.FindDocument(ctx, address.documentAddress(), CurrentDocumentPoint())
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, nil //nolint:nilnil // nil document means it has never been written
	}
	stored, err := s.storage.Document(ctx, record.ID, CurrentDocumentPoint())
	if err != nil {
		return nil, err
	}
	value, _, err := def.materialize(stored)
	return value, err
}

// SnapshotAsOf reads a rewindable conversation document at one visible entry.
func (s *Session) SnapshotAsOf(ctx context.Context, def *DocDefinition, conversationID ConversationID, key string, at EntryID) (JSONObject, error) {
	address, err := def.Address(&conversationID, nil, key)
	if err != nil {
		return nil, err
	}
	entry, err := s.storage.VisibleEntry(ctx, conversationID, at)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, newError(msgEntryNotFoundID, ErrEntryNotFound, at)
	}
	point := DocumentPointAt(entry.CommitSeq)
	record, err := s.storage.FindDocument(ctx, address.documentAddress(), point)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, nil //nolint:nilnil // nil document means it has never been written
	}
	stored, err := s.storage.Document(ctx, record.ID, point)
	if err != nil {
		return nil, err
	}
	value, _, err := def.materialize(stored)
	return value, err
}
