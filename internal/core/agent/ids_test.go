package agent

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// fixedReader returns the given bytes once, then io.EOF.
type fixedReader struct{ data []byte }

func (r *fixedReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

func testNow() time.Time { return time.Date(2026, 12, 19, 1, 2, 3, 0, time.UTC) }

func TestShouldRenderCanonicalUUIDWhenNewIDRuns(t *testing.T) {
	r := bytes.NewReader([]byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10})

	id, err := NewID(testNow(), r)
	if err != nil {
		t.Fatalf("NewID error: %v", err)
	}
	if got, want := id.String(), string(id); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	if len(id) != 36 {
		t.Fatalf("len(id) = %d, want 36", len(id))
	}
	for _, i := range []int{8, 13, 18, 23} {
		if id[i] != '-' {
			t.Errorf("id[%d] = %q, want '-'", i, id[i])
		}
	}
	if got, want := id, ID("01a28bd1-f6f8-7708-890a-0b0c0d0e0f10"); got != want {
		t.Errorf("NewID = %q, want %q", got, want)
	}
}

func TestShouldEncodeMillisecondTimestampWhenNewIDRuns(t *testing.T) {
	// 2026-12-19T01:02:03Z is 1797642123000 ms = 0x1a28bd1f6f8.
	r := bytes.NewReader(make([]byte, 16))
	now := time.Date(2026, 12, 19, 1, 2, 3, 0, time.UTC)

	id, err := NewID(now, r)
	if err != nil {
		t.Fatalf("NewID error: %v", err)
	}
	if got, want := string(id[:8]), "01a28bd1"; got != want {
		t.Errorf("timestamp prefix = %q, want %q", got, want)
	}
}

func TestShouldSetVersionSevenNibbleWhenRandomByteIsHigh(t *testing.T) {
	data := []byte{0, 0, 0, 0, 0, 0, 0xff, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10}
	id, err := NewID(testNow(), bytes.NewReader(data))
	if err != nil {
		t.Fatalf("NewID error: %v", err)
	}
	if id[14] != '7' {
		t.Errorf("version nibble = %q, want '7'", id[14])
	}
}

func TestShouldSetVariantBitsWhenRandomByteIsHigh(t *testing.T) {
	data := []byte{0, 0, 0, 0, 0, 0, 0x07, 0x08, 0xff, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10}
	id, err := NewID(testNow(), bytes.NewReader(data))
	if err != nil {
		t.Fatalf("NewID error: %v", err)
	}
	// 0xff masked with 0x3f and or'd with 0x80 is 0xbf.
	if got, want := string(id[19]), "b"; got != want {
		t.Errorf("variant nibble = %q, want %q", got, want)
	}
}

func TestShouldSortChronologicallyWhenNewIDsAreCreatedOverTime(t *testing.T) {
	earlier, err := NewID(testNow(), bytes.NewReader(make([]byte, 16)))
	if err != nil {
		t.Fatalf("NewID error: %v", err)
	}
	later, err := NewID(testNow().Add(time.Millisecond), bytes.NewReader(make([]byte, 16)))
	if err != nil {
		t.Fatalf("NewID error: %v", err)
	}
	if earlier >= later {
		t.Errorf("earlier %q is not before later %q", earlier, later)
	}
}

func TestShouldRepeatWhenGivenTheSameFixedInput(t *testing.T) {
	data := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	first, err := NewID(testNow(), bytes.NewReader(data))
	if err != nil {
		t.Fatalf("first NewID error: %v", err)
	}
	second, err := NewID(testNow(), bytes.NewReader(data))
	if err != nil {
		t.Fatalf("second NewID error: %v", err)
	}
	if first != second {
		t.Errorf("IDs = %q and %q, want identical for identical inputs", first, second)
	}
}

func TestShouldReturnErrRandomSourceWhenReaderIsShort(t *testing.T) {
	_, err := NewID(testNow(), strings.NewReader("too short"))
	if !errors.Is(err, ErrRandomSource) {
		t.Errorf("NewID error = %v, want ErrRandomSource", err)
	}
}

func TestShouldFailWhenReaderIsEmpty(t *testing.T) {
	_, err := NewID(testNow(), &fixedReader{})
	if !errors.Is(err, ErrRandomSource) {
		t.Errorf("NewID error = %v, want ErrRandomSource", err)
	}
}

func TestShouldKeepIDWhenAgentIsBuilt(t *testing.T) {
	a := New("agent-1", &Options{})

	if got := a.ID(); got != "agent-1" {
		t.Errorf("ID() = %q, want agent-1", got)
	}
}

func TestShouldGenerateValidShapeWhenReaderIsNil(t *testing.T) {
	id, err := NewID(testNow(), nil)
	if err != nil {
		t.Fatalf("NewID error: %v", err)
	}
	if len(id) != 36 {
		t.Errorf("len(id) = %d, want 36", len(id))
	}
	if id[14] != '7' {
		t.Errorf("version nibble = %q, want '7'", id[14])
	}
}
