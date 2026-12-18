package sessions

import (
	"fmt"
	"os"
	"path/filepath"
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
	s, err := CreateStore(root, "/work/proj", StoreOptions{})
	if err != nil {
		b.Fatalf("CreateStore() error = %v", err)
	}
	b.Cleanup(func() { _ = s.Close() })
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		msg := transport.Message{Role: transport.RoleUser, Text: "hi"}
		if _, err := s.AppendMessage(&msg, MessageMeta{}); err != nil {
			b.Fatalf("AppendMessage() error = %v", err)
		}
	}
}

func BenchmarkStoreTranscript(b *testing.B) {
	s := &Store{
		entries: make([]Entry, 0, 1000),
		byID:    make(map[string]Entry, 1000),
	}
	for i := range 500 {
		parent := ""
		if i > 0 {
			parent = fmt.Sprintf("e-%d", i)
		}
		message := transport.Message{Role: transport.RoleUser, Text: "hi"}
		if i%2 == 1 {
			message.Role = transport.RoleAssistant
		}
		entry := Entry{
			ID:       fmt.Sprintf("e-%d", i+1),
			Seq:      int64(i + 1),
			ParentID: parent,
			Kind:     KindMessage,
			Message:  &message,
		}
		if err := s.apply(&entry); err != nil {
			b.Fatalf("apply() error = %v", err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if got := len(s.Transcript()); got != 500 {
			b.Fatalf("transcript len = %d, want 500", got)
		}
	}
}

func BenchmarkUUIDv7(b *testing.B) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rand := &fixedReader{}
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
	s, err := CreateStore(root, "/work/proj", StoreOptions{})
	if err != nil {
		b.Fatalf("CreateStore() error = %v", err)
	}
	for range 100 {
		msg := transport.Message{Role: transport.RoleUser, Text: "hi"}
		if _, err := s.AppendMessage(&msg, MessageMeta{}); err != nil {
			b.Fatalf("AppendMessage() error = %v", err)
		}
	}
	id := s.ID()
	if err := s.Close(); err != nil {
		b.Fatalf("Close() error = %v", err)
	}
	dir := filepath.Join(root, "--work-proj--")
	if _, err := os.Stat(dir); err != nil {
		b.Fatalf("stat directory error = %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		reopened, err := OpenStore(root, id, StoreOptions{})
		if err != nil {
			b.Fatalf("OpenStore() error = %v", err)
		}
		if err := reopened.Close(); err != nil {
			b.Fatalf("Close() error = %v", err)
		}
	}
}
