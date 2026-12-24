package agent

import (
	"bytes"
	"testing"
	"time"
)

func BenchmarkNewID(b *testing.B) {
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := NewID(now, nil); err != nil {
			b.Fatalf("NewID error: %v", err)
		}
	}
}

func BenchmarkNewIDFixedReader(b *testing.B) {
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	seed := make([]byte, 16)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := NewID(now, bytes.NewReader(seed)); err != nil {
			b.Fatalf("NewID error: %v", err)
		}
	}
}
