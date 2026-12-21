package sessions

import "context"

// Storage is the atomic persistence contract for session records and documents.
type Storage interface {
	// Commit persists batches in order, each as one atomic commit with its own
	// sequence. receive is called once per durable batch, in order.
	Commit(ctx context.Context, batches [][]StorageWrite, receive func(index int, seq Seq)) (CommitResult, error)
	// MintID returns a fresh ID above every ID this storage has issued or seen.
	MintID(ctx context.Context) (ID, error)

	Conversation(ctx context.Context, id ConversationID) (*ConversationRecord, error)
	ScanConversations(ctx context.Context, query ConversationQuery, limit int, cursor *Cursor) (Page[ConversationRecord], error)

	Entry(ctx context.Context, id EntryID) (*StoredEntry, error)
	VisibleEntry(ctx context.Context, conversationID ConversationID, id EntryID) (*StoredEntry, error)
	FindLatestHeadMarker(ctx context.Context, conversationID ConversationID, atOrBefore *EntryID) (*EntryRecord, error)
	ScanEntries(ctx context.Context, query EntryQuery, limit int, cursor *Cursor) (Page[EntryRecord], error)

	Task(ctx context.Context, id TaskID) (*TaskRecord, error)
	ScanTasks(ctx context.Context, query TaskQuery, limit int, cursor *Cursor) (Page[TaskRecord], error)

	Submission(ctx context.Context, id SubmissionID) (*SubmissionRecord, error)
	ScanSubmissions(ctx context.Context, query SubmissionQuery, limit int, cursor *Cursor) (Page[SubmissionRecord], error)
	SubmissionByRequest(ctx context.Context, conversationID ConversationID, requestID string) (*SubmissionRecord, error)

	FindDocument(ctx context.Context, address DocumentAddress, at DocumentPoint) (*DocumentRecord, error)
	Document(ctx context.Context, id DocumentID, at DocumentPoint) (*StoredDocument, error)
	ScanDocuments(ctx context.Context, query DocumentQuery, limit int, cursor *Cursor) (Page[DocumentRecord], error)

	Close(ctx context.Context) error
}

// scanStart resolves a scan's order and position from its query and cursor.
func scanStart(requested ScanOrder, cursor *Cursor, fallback ScanOrder) (ScanOrder, *ID, error) {
	if requested != "" && requested != Ascending && requested != Descending {
		return "", nil, requestError(msgInvalidScanOrder, requested)
	}
	if cursor == nil {
		order := requested
		if order == "" {
			order = fallback
		}
		return order, nil, nil
	}
	if cursor.Order != "" && cursor.Order != Ascending && cursor.Order != Descending {
		return "", nil, requestError(msgInvalidCursorOrder)
	}
	order := cursor.Order
	if order == "" {
		order = fallback
	}
	if requested != "" && requested != order {
		return "", nil, requestError(msgCursorOrderMismatch, order, requested)
	}
	after := cursor.After
	return order, &after, nil
}

func pageOf[T any, I ~uint64](values []T, limit int, order ScanOrder, idOf func(T) I) Page[T] {
	if limit < 0 {
		limit = 0
	}
	if len(values) <= limit {
		return Page[T]{Items: values}
	}
	items := values[:limit]
	next := Cursor{After: ID(idOf(items[len(items)-1])), Order: order}
	return Page[T]{Items: items, Next: &next}
}
