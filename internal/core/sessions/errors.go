package sessions

import (
	"errors"
	"fmt"
)

// Errors shared across the sessions package.
var (
	ErrClosed           = errors.New("sessions: closed")
	ErrReadOnly         = errors.New("sessions: read-only")
	ErrPoisoned         = errors.New("sessions: storage is poisoned and must be reopened")
	ErrReadAfterWrite   = errors.New("sessions: cannot read tables after the first table write")
	ErrSessionFailed    = errors.New("sessions: session failed after a storage error")
	ErrLocked           = errors.New("sessions: session is locked")
	ErrCorrupt          = errors.New("sessions: corrupt session file")
	ErrSessionNotFound  = errors.New("sessions: session not found")
	ErrEntryNotFound    = errors.New("sessions: entry not found")
	ErrInvalidTarget    = errors.New("sessions: target is not a visible message entry")
	ErrTurnActive       = errors.New("sessions: turn is active")
	ErrUnsupported      = errors.New("sessions: unsupported")
	ErrNothingToCompact = errors.New("sessions: nothing to compact")
)

// StorageRequestError is a read rejected for an invalid request, not a failed storage.
type StorageRequestError struct{ Message string }

func (e *StorageRequestError) Error() string { return e.Message }

func requestError(format string, args ...any) error {
	return &StorageRequestError{Message: fmt.Sprintf(format, args...)}
}

func newError(format string, args ...any) error {
	return fmt.Errorf(format, args...)
}

// Error message formats. All package error text lives here so it can be changed
// in one place.
const (
	// General, ids, slug, lock and store.
	msgRandSessionID             = "sessions: random session id: %w"
	msgWorkingDirRequired        = "sessions: working directory is required"
	msgResolveCWD                = "sessions: resolve cwd: %w"
	msgOpenLock                  = "sessions: open session lock: %w"
	msgRootRequired              = "sessions: root is required"
	msgCannotCreateReadOnly      = "sessions: cannot create a read-only session: %w"
	msgCreateWorkspaceDir        = "sessions: create workspace directory: %w"
	msgCreateSessionDir          = "sessions: create session directory: %w"
	msgSessionIDRequired         = "sessions: session id is required"
	msgLegacyReadOnly            = "sessions: legacy jsonc session %s must be migrated before read-only open"
	msgIDMismatch                = "%w: id %v does not match session %s"
	msgFindSession               = "sessions: find session: %w"
	msgSessionMultipleWorkspaces = "%w: session %s exists in multiple workspaces"
	msgSessionNotFound           = "%w: %s"
	msgMessageRequired           = "sessions: message is required"
	msgToolEntryMissing          = "%w: tool entry missing call id or name"
	msgEntryRole                 = "%w: entry has role %q"
	msgToolCallMissing           = "%w: tool call missing id or name"
	msgInvalidToolArgs           = "%w: invalid tool arguments"
	msgReadLegacy                = "sessions: read legacy session: %w"
	msgCorruptCause              = "%w: %w"
	msgInvalidLegacy             = "%w: invalid legacy session"
	msgCreateMigratedDir         = "sessions: create migrated directory: %w"

	// Documents.
	msgDocDefinitionNil         = "sessions: document definition is nil"
	msgDocKindRequired          = "sessions: document kind is required"
	msgDocVersionPositive       = "sessions: document %s version must be positive"
	msgDocScopeNoHistory        = "sessions: document %s scope %s has no history or fork"
	msgDocConversationHistory   = "sessions: document %s conversation history must be latest or rewindable"
	msgDocAsOfFork              = "sessions: document %s asOf fork requires rewindable history"
	msgDocConversationFork      = "sessions: document %s conversation fork must be asOf, current or initial"
	msgDocUnknownScope          = "sessions: document %s has unknown scope %q"
	msgDocFamilyKey             = "sessions: document %s family key is required"
	msgDocNotFamily             = "sessions: document %s is not a family"
	msgDocConversationID        = "sessions: document %s requires a conversation ID"
	msgDocTaskID                = "sessions: document %s requires a task ID"
	msgDocMismatch              = "sessions: document %d (%s) does not match the supplied definition"
	msgDocMismatchSemantics     = "sessions: document %d (%s) does not match the supplied definition semantics"
	msgDocNewerVersion          = "sessions: document %d (%s) has newer version %d than %d"
	msgDocRequiresMigration     = "sessions: document %d (%s) requires migration from version %d"
	msgDocNotSessionScoped      = "sessions: document %s is not session-scoped"
	msgDocNotConversationScoped = "sessions: document %s is not conversation-scoped"
	msgDocNotTaskScoped         = "sessions: document %s is not task-scoped"
	msgDocAlreadyAcquired       = "sessions: document %s already acquired with another definition"
	msgDocNoInitial             = "sessions: document %s has no initial value"
	msgDocDisappeared           = "sessions: document %d disappeared"

	// JSON and document deltas.
	msgTrailingJSON             = "trailing JSON data"
	msgJSONNotObject            = "JSON value is not an object"
	msgInvalidPathIndexQ        = "invalid path index %q"
	msgInvalidPathIndexV        = "invalid path index %v"
	msgInvalidPathSegment       = "invalid path segment %v"
	msgDeltaPathNotArray        = "delta path is not an array"
	msgDeltaStringArgument      = "delta string argument is not a string"
	msgDeltaIntegerInvalidCause = "delta integer argument is invalid: %w"
	msgDeltaIntegerNotInteger   = "delta integer argument is not an integer"
	msgDeltaIntegerInvalid      = "delta integer argument is invalid"
	msgDeltaArrayArgument       = "delta array argument is not an array"
	msgDeltaPathIndexRange      = "delta path index %d out of range"
	msgDeltaPathNonContainer    = "delta path segment enters a non-container"
	msgDeltaSetIndexRange       = "delta set index %d out of range"
	msgDeltaSetTarget           = "delta set target is not a container"
	msgDeltaDeleteEmpty         = "delta delete path is empty"
	msgDeltaDeleteMissing       = "delta delete path is missing"
	msgDeltaDeleteIndexRange    = "delta delete index %d out of range"
	msgDeltaDeleteTarget        = "delta delete target is not a container"
	msgDeltaOpEmpty             = "delta op is empty"
	msgDeltaRArity              = "delta r arity"
	msgDeltaSArity              = "delta s arity"
	msgDeltaDArity              = "delta d arity"
	msgDeltaAArity              = "delta a arity"
	msgDeltaTArity              = "delta t arity"
	msgDeltaPArity              = "delta p arity"
	msgDeltaPTarget             = "delta p target is not an array"
	msgDeltaPRange              = "delta p range out of bounds"
	msgDeltaMArity              = "delta m arity"
	msgDeltaMPermutationLength  = "delta m permutation length mismatch"
	msgDeltaMPermutationIndex   = "delta m permutation index invalid"
	msgUnknownDeltaOp           = "unknown delta op %q"
	msgCannotReplaceRoot        = "cannot replace root"
	msgDeltaReplaceIndex        = "delta replace index out of range"
	msgDeltaReplaceTarget       = "delta replace target is not a container"
	msgDeltaAppendTarget        = "delta append target is not a string"
	msgDeltaAppendIndex         = "delta append index out of range"
	msgDeltaAppendContainer     = "delta append target is not a container"
	msgDeltaTruncateTarget      = "delta truncate target is not a string"
	msgDeltaTruncateIndex       = "delta truncate index out of range"
	msgDeltaTruncateContainer   = "delta truncate target is not a container"
	msgDocContentVersion        = "document content version must be positive"
	msgDocBaseMissing           = "document base is missing value"
	msgDocBaseNotObject         = "document base value is not an object"
	msgDocDeltaMissingOps       = "document delta is missing ops"
	msgUnknownDocContentKind    = "unknown document content kind %q"

	// Session, storage and transactions.
	msgSessionFailed                = "%w: %v"
	msgEntryNotFoundID              = "%w: %d"
	msgInvalidScanOrder             = "invalid scan order: %q"
	msgInvalidCursorOrder           = "invalid storage cursor order"
	msgCursorOrderMismatch          = "the cursor continues a %s scan; the query asks for %s"
	msgReadAfterWrite               = "%w: %s cannot read tables after the first table write"
	msgIDBelongsToConversation      = "ID %d already belongs to conversation"
	msgConversationOwnerNotFound    = "conversation owner task %d does not exist"
	msgConversationOwnerIs          = "conversation owner task %d is %s"
	msgConversationOwnerAbort       = "conversation owner task %d is abort-marked"
	msgUnknownConversationOwnership = "unknown conversation ownership %q"
	msgEntryNotVisible              = "entry %d is not visible from conversation %d"
	msgForkMultipleDocuments        = "fork selects multiple source documents for %s"
	msgEntryKindRequired            = "sessions: entry kind is required"
	msgTaskKindVersionRequired      = "sessions: task kind and version are required"
	msgTaskOwnerNotFound            = "task owner %d does not exist"
	msgTaskOwnerIs                  = "task owner %d is %s"
	msgTaskOwnerAbort               = "task owner %d is abort-marked"
	msgChildTaskBackground          = "a child task cannot be background"
	msgChildTaskConversation        = "a child task lives in its owner's conversation %d"
	msgCreateTaskConversation       = "create task requires a conversation ID"
	msgUnknownTaskOwnership         = "unknown task ownership %q"
	msgSubmissionNotFound           = "submission %d does not exist"
	msgTaskIdentityRequired         = "sessions: task id, kind and version are required"
	msgTaskStatusRequired           = "sessions: task %d state status is required"
	msgTaskTerminalCandidate        = "task %d already has a terminal candidate"
	msgTaskConversationChange       = "task %d cannot change conversations"
	msgSubmissionNotPlaced          = "submission %d is not a placed input or continue"
	msgSubmissionNotQueued          = "submission %d is not queued"
	msgSignalNameKeyRequired        = "signal name and key are required"

	// Memory storage.
	msgMemoryClosed             = "%w: memory storage is closed"
	msgCommitSequence           = "commit sequence %d does not strictly increase"
	msgDocumentCopyMissing      = "document.copy is missing its source or record"
	msgForkSourceChanged        = "fork source document %d is changed in the copy batch"
	msgForkSourceUnreadable     = "fork source document %d cannot be read"
	msgForkSourceMismatch       = "fork source document %d does not match the copied record"
	msgDocumentWriteMissing     = "document write is missing its record"
	msgConversationWriteMissing = "conversation write is missing its value"
	msgEntryWriteMissing        = "entry write is missing its value"
	msgTaskWriteMissing         = "task write is missing its value"
	msgSubmissionWriteMissing   = "submission write is missing its value"
	msgUnknownStorageWrite      = "unknown storage write type %q"
	msgIDBelongs                = "ID %d already belongs to %s"
	msgIDWrittenTwice           = "ID %d is written more than once"
	msgIDTwoRecordTypes         = "ID %d is written as two record types"
	msgDocCreateMissingRecord   = "document.create is missing its record"
	msgDocCreateMissingContent  = "document.create is missing its content"
	msgDocChangeMissingContent  = "document.change is missing its content"
	msgDocMultipleContent       = "document %d has more than one content command"
	msgDocRetiredTwice          = "document %d is retired more than once"
	msgUnknownDocument          = "unknown document: %d"
	msgDocumentAlreadyExists    = "document %d already exists"
	msgDocumentRetired          = "document %d is retired"
	msgDocDeltaNoBase           = "document %d delta has no base"
	msgDocVersionNeedsBase      = "document %d version transition requires a base"
	msgDocAddressCurrent        = "document address already has a current incarnation"
	msgUnknownConversation      = "unknown conversation: %d"

	// JSONL storage.
	msgUnknownMainOperation      = "unknown main operation %q"
	msgMainValueMissing          = "%s missing value"
	msgDocumentRetireMissingID   = "document.retire missing id"
	msgMissingIDOrOrdinal        = "%s missing id or ordinal"
	msgDocumentCreateMissing     = "document.create missing record or ordinal"
	msgNegativeOrdinal           = "%s has negative ordinal"
	msgCreateStorageDir          = "sessions: create storage directory: %w"
	msgCreateMainLog             = "sessions: create main log: %w"
	msgReadStorageFile           = "sessions: read %s: %w"
	msgInvalidUTF8               = "%w: invalid UTF-8 in %s line %d"
	msgMalformedCommit           = "malformed commit marker at line %d: %w"
	msgInvalidCommitMarker       = "invalid commit marker at line %d"
	msgInvalidWriteInCommit      = "invalid write in commit %d: %w"
	msgTruncateTornCommit        = "sessions: truncate torn commit marker: %w"
	msgCommitSequenceIncrease    = "%w: commit sequence does not strictly increase"
	msgListStorageDir            = "sessions: list storage directory: %w"
	msgMalformedSidecar          = "malformed sidecar record in %s line %d: %w"
	msgInvalidSidecar            = "invalid sidecar record in %s line %d"
	msgInvalidSidecarPayload     = "invalid sidecar payload in %s line %d: %w"
	msgUnknownSidecarPayload     = "unknown sidecar payload type in %s line %d"
	msgTruncateTornSidecar       = "sessions: truncate torn sidecar: %w"
	msgSidecarOutOfOrder         = "%w: sidecar records are out of order in %s"
	msgInvalidTask               = "%w: invalid task: %w"
	msgInvalidConversation       = "%w: invalid conversation: %w"
	msgInvalidEntry              = "%w: invalid entry: %w"
	msgInvalidSubmission         = "%w: invalid submission: %w"
	msgMissingTaskSidecar        = "%w: missing task sidecar record in commit %d"
	msgSidecarConfirmedTwice     = "%w: sidecar record %s is confirmed more than once"
	msgTaskSidecarMismatch       = "%w: task sidecar payload mismatch in commit %d"
	msgInvalidTaskSidecar        = "%w: invalid task sidecar: %w"
	msgTaskSidecarIDMismatch     = "%w: task sidecar id mismatch in commit %d"
	msgDocumentSidecarMismatch   = "%w: document sidecar mismatch in commit %d"
	msgMissingDocumentSidecar    = "%w: missing confirmed document sidecar record %s at sequence %d"
	msgDocumentCreationBase      = "%w: document creation lacks a base in commit %d"
	msgInvalidCommittedState     = "%w: invalid committed state at sequence %d: %w"
	msgConfirmedAfterUnconfirmed = "%w: confirmed sidecar record follows an unconfirmed tail in %s"
	msgRemoveReclaimed           = "sessions: remove reclaimed sidecar: %w"
	msgEncodeReclaimed           = "sessions: encode reclaimed sidecar: %w"
	msgWriteReclaimed            = "sessions: write reclaimed file: %w"
	msgReplaceReclaimed          = "sessions: replace reclaimed file: %w"
	msgOpenForFlush              = "sessions: open %s for flush: %w"
	msgFlushFile                 = "sessions: flush %s: %w"
	msgOpenDirectoryFlush        = "sessions: open directory for flush: %w"
	msgFlushDirectory            = "sessions: flush directory: %w"
	msgPoisonedCause             = "%w: %v"
	msgPruneRewriteFailed        = "%w: rewrite compacted main log: %w"
	msgAppendToFile              = "append to %s: %w"
	msgUnresolvedDocumentCopy    = "unresolved document.copy reached JSONL encoding"
	msgUnknownWriteType          = "unknown storage write type %q"
	msgForkSourceCannotRead      = "sessions: fork source document %d cannot be read"
)
