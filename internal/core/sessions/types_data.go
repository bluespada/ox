package sessions

import (
	"encoding/json"

	"github.com/bluespada/ox/internal/protocol"
)

// JSONObject is one mutable JSON object value.
type JSONObject map[string]any

// Op is one Chord document delta operation: r, s, d, a, t, p or m.
type Op []any

// ConversationParent names the fork source and the inclusive parent entry.
type ConversationParent struct {
	ConversationID ConversationID `json:"conversationId"`
	At             EntryID        `json:"at"`
}

// ConversationOwner attributes a conversation to a creating task.
type ConversationOwner struct {
	ConversationID ConversationID `json:"conversationId"`
	TaskID         TaskID         `json:"taskId"`
}

// ConversationRecord is the immutable identity and ancestry of a transcript scope.
type ConversationRecord struct {
	ID     ConversationID      `json:"id"`
	Parent *ConversationParent `json:"parent,omitempty"`
	Owner  *ConversationOwner  `json:"owner,omitempty"`
}

// ContextEdit overrides one visible entry's contribution to model context.
type ContextEdit struct {
	Target   EntryID            `json:"target"`
	Action   string             `json:"action"`
	Messages []protocol.Message `json:"messages,omitempty"`
}

// EntryRecord is one immutable transcript event with model-facing and
// application-facing payloads.
type EntryRecord struct {
	ID             EntryID            `json:"id"`
	ConversationID ConversationID     `json:"conversationId"`
	Kind           string             `json:"kind"`
	Model          []protocol.Message `json:"model,omitempty"`
	Data           json.RawMessage    `json:"data,omitempty"`
	Head           *EntryID           `json:"head,omitempty"`
	Edits          []ContextEdit      `json:"edits,omitempty"`
	ByTaskID       *TaskID            `json:"byTaskId,omitempty"`
}

// EntryDraft is supplied before Session assigns identity and attribution.
type EntryDraft struct {
	Kind     string
	Model    []protocol.Message
	Data     json.RawMessage
	Head     *EntryID
	HeadSelf bool
	Edits    []ContextEdit
}

// StoredEntry is an entry and the sequence of the commit that persisted it.
type StoredEntry struct {
	Entry     EntryRecord `json:"entry"`
	CommitSeq Seq         `json:"commitSeq"`
}

// TaskStatus is one durable task lifecycle status.
type TaskStatus string

const (
	TaskPending    TaskStatus = "pending"
	TaskRunning    TaskStatus = "running"
	TaskWaiting    TaskStatus = "waiting"
	TaskSleeping   TaskStatus = "sleeping"
	TaskCompleting TaskStatus = "completing"
	TaskTerminal   TaskStatus = "terminal"
)

// TaskState is the persisted execution state of a task.
type TaskState struct {
	Status     TaskStatus      `json:"status"`
	Checkpoint json.RawMessage `json:"checkpoint,omitempty"`
	Wake       json.RawMessage `json:"wake,omitempty"`
	Outcome    json.RawMessage `json:"outcome,omitempty"`
	On         []TaskID        `json:"on,omitempty"`
	Policy     json.RawMessage `json:"policy,omitempty"`
	Until      *int64          `json:"until,omitempty"`
	Signals    json.RawMessage `json:"signals,omitempty"`
}

// TaskRecord is the complete replacement record of one durable task.
type TaskRecord struct {
	Trace            json.RawMessage            `json:"trace,omitempty"`
	Links            []json.RawMessage          `json:"links,omitempty"`
	ID               TaskID                     `json:"id"`
	ConversationID   ConversationID             `json:"conversationId"`
	Kind             string                     `json:"kind"`
	Version          int                        `json:"version"`
	Input            json.RawMessage            `json:"input"`
	Owner            *TaskID                    `json:"owner,omitempty"`
	Background       bool                       `json:"background"`
	AbortRequested   bool                       `json:"abortRequested"`
	AbortReason      string                     `json:"abortReason,omitempty"`
	AbandonOnRestart bool                       `json:"abandonOnRestart,omitempty"`
	StartedAt        *int64                     `json:"startedAt,omitempty"`
	EndedAt          *int64                     `json:"endedAt,omitempty"`
	Restarts         *int                       `json:"restarts,omitempty"`
	State            TaskState                  `json:"state"`
	Memos            map[string]json.RawMessage `json:"memos,omitempty"`
}

// TaskOptions selects the owner and conversation of a new task.
type TaskOptions struct {
	Ownership        ConversationOwnership
	ConversationID   *ConversationID
	Background       bool
	AbandonOnRestart bool
}

// ConversationOwnership records whether a created conversation is owned.
type ConversationOwnership struct {
	Kind   string `json:"kind"`
	TaskID TaskID `json:"taskId,omitempty"`
}

// TaskSpec supplies the initial state of a task created by a transaction.
type TaskSpec struct {
	Kind       string
	Version    int
	Input      json.RawMessage
	Checkpoint json.RawMessage
}

// SubmissionNotify names the task and signal key a settlement delivers to.
type SubmissionNotify struct {
	TaskID TaskID `json:"taskId"`
	Key    string `json:"key"`
}

// SubmissionRecord is the durable lifecycle of one admitted user input.
type SubmissionRecord struct {
	Trace          json.RawMessage   `json:"trace,omitempty"`
	ID             SubmissionID      `json:"id"`
	ConversationID ConversationID    `json:"conversationId"`
	RequestID      string            `json:"requestId,omitempty"`
	Notify         *SubmissionNotify `json:"notify,omitempty"`
	Type           string            `json:"type"`
	Status         string            `json:"status"`
	Entry          *EntryID          `json:"entry,omitempty"`
	Answer         *EntryID          `json:"answer,omitempty"`
	Reason         string            `json:"reason,omitempty"`
	Detail         json.RawMessage   `json:"detail,omitempty"`
}

// SubmissionSettlement settles a placed submission.
type SubmissionSettlement struct {
	Status string
	Answer EntryID
	Reason string
	Detail json.RawMessage
}

// SubmissionCreate supplies a raw submission before the Session assigns an ID.
type SubmissionCreate struct {
	Trace          json.RawMessage
	ConversationID ConversationID
	RequestID      string
	Notify         *SubmissionNotify
	Type           string
	Status         string
	Entry          *EntryID
	Answer         *EntryID
	Reason         string
	Detail         json.RawMessage
}

// DocumentScope is the owner namespace of a document.
type DocumentScope struct {
	Kind           string          `json:"kind"`
	ConversationID *ConversationID `json:"conversationId,omitempty"`
	TaskID         *TaskID         `json:"taskId,omitempty"`
}

// DocumentAddress is the logical identity of a singleton or family member.
type DocumentAddress struct {
	Kind  string        `json:"kind"`
	Scope DocumentScope `json:"scope"`
	Key   string        `json:"key,omitempty"`
}

// DocumentCreate is a document incarnation before storage stamps its sequence.
type DocumentCreate struct {
	ID      DocumentID    `json:"id"`
	Kind    string        `json:"kind"`
	Key     string        `json:"key,omitempty"`
	Scope   DocumentScope `json:"scope"`
	History string        `json:"history,omitempty"`
	Fork    string        `json:"fork,omitempty"`
}

// DocumentRecord is one persisted document incarnation lifetime.
type DocumentRecord struct {
	ID        DocumentID    `json:"id"`
	Kind      string        `json:"kind"`
	Key       string        `json:"key,omitempty"`
	Scope     DocumentScope `json:"scope"`
	History   string        `json:"history,omitempty"`
	Fork      string        `json:"fork,omitempty"`
	CreatedAt Seq           `json:"createdAt"`
	RetiredAt *Seq          `json:"retiredAt,omitempty"`
}

// Create returns the creation fields of a persisted record.
func (r *DocumentRecord) Create() DocumentCreate {
	return DocumentCreate{ID: r.ID, Kind: r.Kind, Key: r.Key, Scope: r.Scope, History: r.History, Fork: r.Fork}
}

// Address returns the logical address of the incarnation.
func (r *DocumentRecord) Address() DocumentAddress {
	return DocumentAddress{Kind: r.Kind, Scope: r.Scope, Key: r.Key}
}

// DocumentCopySource selects a source document and point for a fork copy.
type DocumentCopySource struct {
	ID DocumentID    `json:"id"`
	At DocumentPoint `json:"at"`
}

// DocumentPoint is either the current state or one historical commit sequence.
type DocumentPoint struct {
	Current bool
	Seq     Seq
}

// MarshalJSON encodes "current" or a sequence number.
func (p DocumentPoint) MarshalJSON() ([]byte, error) {
	if p.Current {
		return []byte(`"current"`), nil
	}
	return json.Marshal(p.Seq)
}

// UnmarshalJSON decodes "current" or a sequence number.
func (p *DocumentPoint) UnmarshalJSON(data []byte) error {
	if string(data) == `"current"` {
		p.Current = true
		p.Seq = 0
		return nil
	}
	var seq Seq
	if err := json.Unmarshal(data, &seq); err != nil {
		return err
	}
	p.Current = false
	p.Seq = seq
	return nil
}

// DocumentContent is one checkpoint base or delta batch.
type DocumentContent struct {
	Version int
	Kind    string
	Value   JSONObject
	Ops     []Op
}

// MarshalJSON encodes a base with value or a delta with ops.
func (c DocumentContent) MarshalJSON() ([]byte, error) {
	if c.Kind == "base" {
		return json.Marshal(struct {
			Version int        `json:"version"`
			Kind    string     `json:"kind"`
			Value   JSONObject `json:"value"`
		}{c.Version, c.Kind, c.Value})
	}
	return json.Marshal(struct {
		Version int    `json:"version"`
		Kind    string `json:"kind"`
		Ops     []Op   `json:"ops"`
	}{c.Version, c.Kind, c.Ops})
}

// UnmarshalJSON decodes a base or delta content.
func (c *DocumentContent) UnmarshalJSON(data []byte) error {
	var raw struct {
		Version int             `json:"version"`
		Kind    string          `json:"kind"`
		Value   json.RawMessage `json:"value"`
		Ops     json.RawMessage `json:"ops"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Version < 1 {
		return newError(msgDocContentVersion)
	}
	c.Version = raw.Version
	c.Kind = raw.Kind
	c.Value = nil
	c.Ops = nil
	switch raw.Kind {
	case "base":
		if len(raw.Value) == 0 {
			return newError(msgDocBaseMissing)
		}
		if err := decodeJSON(raw.Value, &c.Value); err != nil {
			return err
		}
		if c.Value == nil {
			return newError(msgDocBaseNotObject)
		}
	case "delta":
		if len(raw.Ops) == 0 {
			return newError(msgDocDeltaMissingOps)
		}
		if err := decodeJSON(raw.Ops, &c.Ops); err != nil {
			return err
		}
		if c.Ops == nil {
			c.Ops = []Op{}
		}
	default:
		return newError(msgUnknownDocContentKind, raw.Kind)
	}
	return nil
}

// StoredDocument is a materialized document value at one point.
type StoredDocument struct {
	Record          DocumentRecord `json:"record"`
	Version         int            `json:"version"`
	Value           JSONObject     `json:"value"`
	DeltasSinceBase int            `json:"deltasSinceBase"`
}

// StorageWriteType names one mutation in an atomic storage commit.
type StorageWriteType string

const (
	WriteConversation   StorageWriteType = "conversation"
	WriteEntry          StorageWriteType = "entry"
	WriteTask           StorageWriteType = "task"
	WriteSubmission     StorageWriteType = "submission"
	WriteDocumentCreate StorageWriteType = "document.create"
	WriteDocumentCopy   StorageWriteType = "document.copy"
	WriteDocumentChange StorageWriteType = "document.change"
	WriteDocumentRetire StorageWriteType = "document.retire"
)

// StorageWrite is one record or document mutation in an atomic commit.
type StorageWrite struct {
	Type         StorageWriteType
	Conversation *ConversationRecord
	Entry        *EntryRecord
	Task         *TaskRecord
	Submission   *SubmissionRecord
	Record       *DocumentCreate
	Source       *DocumentCopySource
	Content      *DocumentContent
	ID           DocumentID
}

// CommitResult reports how many batches stored and, when one was refused, why.
type CommitResult struct {
	Stored  int
	Refused error
}

// ScanOrder is ascending (oldest first) or descending (newest first).
type ScanOrder string

const (
	Ascending  ScanOrder = "ascending"
	Descending ScanOrder = "descending"
)

// Cursor is backend-owned continuation state for a scan.
type Cursor struct {
	After ID        `json:"after"`
	Order ScanOrder `json:"order,omitempty"`
}

// Page is one scan result and its optional continuation.
type Page[T any] struct {
	Items []T
	Next  *Cursor
}

// ConversationQuery filters a conversation scan.
type ConversationQuery struct {
	OwnerConversationID *ConversationID
	OwnerTaskID         *TaskID
	Order               ScanOrder
}

// EntryQuery filters a fork-aware entry scan.
type EntryQuery struct {
	ConversationID ConversationID
	MinEntryID     *EntryID
	MaxEntryID     *EntryID
	Order          ScanOrder
}

// TaskQuery filters a task scan.
type TaskQuery struct {
	ConversationID *ConversationID
	Kind           *string
	Status         *TaskStatus
	AbortRequested *bool
	Background     *bool
	Order          ScanOrder
}

// SubmissionQuery filters a submission scan.
type SubmissionQuery struct {
	ConversationID *ConversationID
	Status         *string
	Order          ScanOrder
}

// DocumentQuery selects incarnations alive in one scope at one point.
type DocumentQuery struct {
	Scope DocumentScope
	At    DocumentPoint
	Kind  string
}

// EntryType identifies one compatibility entry projection.
type EntryType string

const (
	KindMessage EntryType = "message"
	// KindNotice is a local notice entry: an abort, a status line, or an error
	// shown in the transcript outside the conversation.
	KindNotice EntryType = "notice"
)

// Notice levels label the tone of a notice entry.
const (
	NoticeInfo  = "info"
	NoticeWarn  = "warn"
	NoticeError = "error"
)

// Entry is the compatibility projection of one durable message entry.
type Entry struct {
	ID         string
	Type       EntryType
	Timestamp  string
	Message    *protocol.Message
	Model      string
	StopReason protocol.StopReason
	Error      string
	Usage      *protocol.Usage
	// ThinkingMs is how long the model reasoned before answering, on an
	// assistant entry. ToolMs is how long a tool call ran, on a tool entry.
	// TurnMs is the whole turn's elapsed time, on the last entry of the turn.
	ThinkingMs int64
	ToolMs     int64
	TurnMs     int64

	// Compaction, when Type is "compaction", carries the summary and the
	// token counts the compaction recorded.
	Compaction *CompactionSummary

	// Level and Text are set on a notice entry: the tone ("info", "warn",
	// "error") and the message to show.
	Level string
	Text  string
}

// CompactionSummary is one compaction entry's displayed content.
type CompactionSummary struct {
	Summary      string `json:"summary"`
	TokensBefore int    `json:"tokensBefore"`
	TokensAfter  int    `json:"tokensAfter"`
}

// MessageMeta holds assistant metadata stored beside a message.
type MessageMeta struct {
	Model      string
	StopReason protocol.StopReason
	Error      string
	Usage      *protocol.Usage
	ThinkingMs int64
	ToolMs     int64
	TurnMs     int64
}
