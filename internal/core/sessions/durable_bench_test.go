package sessions

import (
	"testing"
	"time"

	"github.com/bluespada/ox/internal/protocol"
)

func BenchmarkAppendMessageDurable(b *testing.B) {
	store, err := CreateStore(b.TempDir(), "/work/proj", StoreOptions{
		Clock:   testOptions().Clock,
		Rand:    testOptions().Rand,
		NoFsync: true,
	})
	if err != nil {
		b.Fatalf("CreateStore() error = %v", err)
	}
	b.Cleanup(func() { _ = store.Close() })
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		message := protocol.Message{Role: protocol.RoleUser, Text: "hi"}
		if _, err := store.AppendMessage(&message, &MessageMeta{}); err != nil {
			b.Fatalf("AppendMessage() error = %v", err)
		}
	}
}

func BenchmarkPartialTextFlush(b *testing.B) {
	now := testOptions().Clock()
	clock := func() time.Time { return now }
	store, err := CreateStore(b.TempDir(), "/work/proj", StoreOptions{Clock: clock, Rand: testOptions().Rand, NoFsync: true})
	if err != nil {
		b.Fatalf("CreateStore() error = %v", err)
	}
	b.Cleanup(func() { _ = store.Close() })
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := store.SetPartial("streamed answer text"); err != nil {
			b.Fatalf("SetPartial() error = %v", err)
		}
	}
}

func BenchmarkEntriesWithTurnDuration(b *testing.B) {
	store, err := CreateStore(b.TempDir(), "/work/proj", StoreOptions{Clock: testOptions().Clock, Rand: testOptions().Rand, NoFsync: true})
	if err != nil {
		b.Fatalf("CreateStore() error = %v", err)
	}
	b.Cleanup(func() { _ = store.Close() })
	for range 100 {
		message := protocol.Message{Role: protocol.RoleUser, Text: "hi"}
		if _, err := store.AppendMessage(&message, &MessageMeta{}); err != nil {
			b.Fatal(err)
		}
	}
	if err := store.SetLastTurnDuration(4000); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if len(store.Entries()) != 100 {
			b.Fatal("Entries() = wrong count")
		}
	}
}
