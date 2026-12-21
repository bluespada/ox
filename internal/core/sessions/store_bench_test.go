package sessions

import (
	"testing"
	"time"

	"github.com/bluespada/ox/internal/schema/transport"
)

func BenchmarkWorkspaceSlug(b *testing.B) {
	for b.Loop() {
		if _, err := WorkspaceSlug("/home/user/workspace/project"); err != nil {
			b.Fatalf("WorkspaceSlug() error = %v", err)
		}
	}
}

func BenchmarkStoreAppend(b *testing.B) {
	root := b.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		b.Fatalf("CreateStore() error = %v", err)
	}
	b.Cleanup(func() { _ = store.Close() })
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		message := transport.Message{Role: transport.RoleUser, Text: "hi"}
		if _, err := store.AppendMessage(&message, MessageMeta{}); err != nil {
			b.Fatalf("AppendMessage() error = %v", err)
		}
	}
}

func BenchmarkStoreTranscript(b *testing.B) {
	store, err := CreateStore(b.TempDir(), "/work/proj", testOptions())
	if err != nil {
		b.Fatalf("CreateStore() error = %v", err)
	}
	b.Cleanup(func() { _ = store.Close() })
	for range 500 {
		message := transport.Message{Role: transport.RoleUser, Text: "hi"}
		if _, err := store.AppendMessage(&message, MessageMeta{}); err != nil {
			b.Fatalf("AppendMessage() error = %v", err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if got := len(store.Transcript()); got != 500 {
			b.Fatalf("transcript len = %d, want 500", got)
		}
	}
}

func BenchmarkUUIDv7(b *testing.B) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rand := fixedRand{bytes: []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if id, err := newSessionID(now, rand); err != nil || len(id) != 36 {
			b.Fatalf("newSessionID() = %q, %v", id, err)
		}
	}
}

func BenchmarkOpenStore(b *testing.B) {
	root := b.TempDir()
	store, err := CreateStore(root, "/work/proj", testOptions())
	if err != nil {
		b.Fatalf("CreateStore() error = %v", err)
	}
	for range 100 {
		message := transport.Message{Role: transport.RoleUser, Text: "hi"}
		if _, err := store.AppendMessage(&message, MessageMeta{}); err != nil {
			b.Fatalf("AppendMessage() error = %v", err)
		}
	}
	id := store.ID()
	if err := store.Close(); err != nil {
		b.Fatalf("Close() error = %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		reopened, err := OpenStore(root, id, testOptions())
		if err != nil {
			b.Fatalf("OpenStore() error = %v", err)
		}
		if err := reopened.Close(); err != nil {
			b.Fatalf("Close() error = %v", err)
		}
	}
}
