package sessions

import (
	"testing"
	"time"
)

func BenchmarkSetSessionSettings(b *testing.B) {
	store, err := CreateStore(b.TempDir(), "/work/proj", testOptions())
	if err != nil {
		b.Fatalf("CreateStore() error = %v", err)
	}
	b.Cleanup(func() { _ = store.Close() })
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := store.SetSessionSettings("acme/fast", "high"); err != nil {
			b.Fatalf("SetSessionSettings() error = %v", err)
		}
	}
}

func BenchmarkListWithSettings(b *testing.B) {
	root := b.TempDir()
	base := testOptions().Clock()
	for i := range 20 {
		opts := testOptions()
		offset := time.Duration(i) * time.Minute
		opts.Clock = func() time.Time { return base.Add(offset) }
		store, err := CreateStore(root, "/work/proj", opts)
		if err != nil {
			b.Fatalf("CreateStore() error = %v", err)
		}
		if err := store.SetSessionSettings("acme/fast", "high"); err != nil {
			b.Fatalf("SetSessionSettings() error = %v", err)
		}
		if err := store.Close(); err != nil {
			b.Fatalf("Close() error = %v", err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		summaries, err := List(root)
		if err != nil {
			b.Fatalf("List() error = %v", err)
		}
		if len(summaries) != 20 || summaries[0].Model != "acme/fast" {
			b.Fatalf("List() = %d summaries, want 20 with settings", len(summaries))
		}
	}
}
