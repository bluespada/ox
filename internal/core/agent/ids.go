package agent

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"time"
)

// ErrRandomSource reports a short read while generating an ID.
var ErrRandomSource = errors.New("agent: random source")

// ID identifies one live agent. It is a UUIDv7 rendered in the canonical
// 8-4-4-4-12 hex form, so IDs created later sort after IDs created earlier.
// It is not a session ID.
type ID string

// String returns the ID in its canonical form.
func (id ID) String() string { return string(id) }

// NewID builds a UUIDv7 from now and r. The 48-bit millisecond timestamp
// fills the first six bytes, the version nibble is 7, and the variant bits
// are 10xx, so lexicographic order matches creation order.
func NewID(now time.Time, r io.Reader) (ID, error) {
	if r == nil {
		r = rand.Reader
	}
	var b [16]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return "", fmt.Errorf("%w: %w", ErrRandomSource, err)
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
	return ID(fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])), nil
}
