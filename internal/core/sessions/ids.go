package sessions

import (
	"crypto/rand"
	"fmt"
	"io"
	"time"
)

const uuidFormatBytes = 16

// NewID builds a session ID (UUIDv7) from now and r. A nil r reads the system
// randomness. Callers that address a live agent before its first turn mints
// the session store use this ID for both, so the runtime identity is the
// session ID from the start.
func NewID(now time.Time, r io.Reader) (string, error) {
	if r == nil {
		r = defaultRand()
	}
	return newSessionID(now, r)
}

// newSessionID builds a UUIDv7 from now and r. The 48-bit millisecond
// timestamp makes IDs sort chronologically.
func newSessionID(now time.Time, r io.Reader) (string, error) {
	var b [uuidFormatBytes]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return "", newError(msgRandSessionID, err)
	}
	ms := uint64(now.UTC().UnixMilli())
	b[0] = byte(ms >> 40)
	b[1] = byte(ms >> 32)
	b[2] = byte(ms >> 24)
	b[3] = byte(ms >> 16)
	b[4] = byte(ms >> 8)
	b[5] = byte(ms)
	b[6] = (b[6] & 0x0f) | 0x70
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

func defaultRand() io.Reader {
	return rand.Reader
}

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
