package sessions

import schema "github.com/bluespada/ox/internal/schema/sessions"

// Shared session data types live in internal/schema/sessions.
type (
	ID                    = schema.ID
	ConversationID        = schema.ConversationID
	EntryID               = schema.EntryID
	TaskID                = schema.TaskID
	SubmissionID          = schema.SubmissionID
	DocumentID            = schema.DocumentID
	Seq                   = schema.Seq
	JSONObject            = schema.JSONObject
	Op                    = schema.Op
	ConversationParent    = schema.ConversationParent
	ConversationOwner     = schema.ConversationOwner
	ConversationRecord    = schema.ConversationRecord
	ContextEdit           = schema.ContextEdit
	EntryRecord           = schema.EntryRecord
	EntryDraft            = schema.EntryDraft
	StoredEntry           = schema.StoredEntry
	TaskStatus            = schema.TaskStatus
	TaskState             = schema.TaskState
	TaskRecord            = schema.TaskRecord
	TaskOptions           = schema.TaskOptions
	ConversationOwnership = schema.ConversationOwnership
	TaskSpec              = schema.TaskSpec
	SubmissionNotify      = schema.SubmissionNotify
	SubmissionRecord      = schema.SubmissionRecord
	SubmissionSettlement  = schema.SubmissionSettlement
	SubmissionCreate      = schema.SubmissionCreate
	DocumentScope         = schema.DocumentScope
	DocumentAddress       = schema.DocumentAddress
	DocumentCreate        = schema.DocumentCreate
	DocumentRecord        = schema.DocumentRecord
	DocumentCopySource    = schema.DocumentCopySource
	DocumentPoint         = schema.DocumentPoint
	DocumentContent       = schema.DocumentContent
	StoredDocument        = schema.StoredDocument
	StorageWriteType      = schema.StorageWriteType
	StorageWrite          = schema.StorageWrite
	CommitResult          = schema.CommitResult
	ScanOrder             = schema.ScanOrder
	Cursor                = schema.Cursor
	Page[T any]           = schema.Page[T]
	ConversationQuery     = schema.ConversationQuery
	EntryQuery            = schema.EntryQuery
	TaskQuery             = schema.TaskQuery
	SubmissionQuery       = schema.SubmissionQuery
	DocumentQuery         = schema.DocumentQuery
	EntryType             = schema.EntryType
	Entry                 = schema.Entry
	MessageMeta           = schema.MessageMeta
	CompactionSummary     = schema.CompactionSummary
)

const (
	RootConversationID = schema.RootConversationID

	TaskPending    = schema.TaskPending
	TaskRunning    = schema.TaskRunning
	TaskWaiting    = schema.TaskWaiting
	TaskSleeping   = schema.TaskSleeping
	TaskCompleting = schema.TaskCompleting
	TaskTerminal   = schema.TaskTerminal

	WriteConversation   = schema.WriteConversation
	WriteEntry          = schema.WriteEntry
	WriteTask           = schema.WriteTask
	WriteSubmission     = schema.WriteSubmission
	WriteDocumentCreate = schema.WriteDocumentCreate
	WriteDocumentCopy   = schema.WriteDocumentCopy
	WriteDocumentChange = schema.WriteDocumentChange
	WriteDocumentRetire = schema.WriteDocumentRetire

	Ascending  = schema.Ascending
	Descending = schema.Descending

	KindMessage = schema.KindMessage
)

func CurrentDocumentPoint() DocumentPoint { return schema.CurrentDocumentPoint() }

func DocumentPointAt(seq Seq) DocumentPoint { return schema.DocumentPointAt(seq) }
