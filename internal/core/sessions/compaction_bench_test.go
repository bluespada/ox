package sessions

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/schema/transport"
)

func benchmarkTranscript(b *testing.B, count int) *Store {
	b.Helper()
	store, err := CreateStore(b.TempDir(), "/work/proj", testOptions())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = store.Close() })
	text := strings.Repeat("a", 4000)
	for i := range count {
		role := transport.RoleUser
		if i%2 == 1 {
			role = transport.RoleAssistant
		}
		message := transport.Message{Role: role, Text: text}
		if _, err := store.AppendMessage(&message, MessageMeta{}); err != nil {
			b.Fatal(err)
		}
	}
	return store
}

func BenchmarkPrepareCompaction(b *testing.B) {
	store := benchmarkTranscript(b, 100)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := store.PrepareCompaction(20000); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompact(b *testing.B) {
	summarizer := &fixedSummarizer{text: "summary"}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		b.StopTimer()
		store := benchmarkTranscript(b, 100)
		b.StartTimer()
		if _, err := store.Compact(context.Background(), 20000, summarizer); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkContextTokens(b *testing.B) {
	store := benchmarkTranscript(b, 100)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if store.ContextTokens() == 0 {
			b.Fatal("ContextTokens() = 0")
		}
	}
}
