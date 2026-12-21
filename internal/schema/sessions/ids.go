package sessions

// ID is one identifier from a storage's global numeric namespace.
type ID uint64

// Named identifiers share the numeric namespace but keep call sites typed.
type (
	ConversationID ID
	EntryID        ID
	TaskID         ID
	SubmissionID   ID
	DocumentID     ID
)

// Seq is the position of one durable commit in a storage.
type Seq uint64

// RootConversationID is the reserved identity of a session's root conversation.
const RootConversationID ConversationID = 1
