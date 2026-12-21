package bm25

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

var (
	benchResults []Result
	benchTokens  []string
)

func benchmarkDocs(n int) []Document {
	vocab := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel", "india", "juliet"}
	docs := make([]Document, n)
	for i := range n {
		parts := make([]string, 24)
		for j := range parts {
			parts[j] = vocab[(i+j*3)%len(vocab)]
		}
		docs[i] = Document{ID: fmt.Sprintf("doc-%d", i), Text: strings.Join(parts, " ")}
	}
	return docs
}

func benchmarkIndex(b *testing.B, n int) *Index {
	b.Helper()
	idx, err := New(benchmarkDocs(n), DefaultOptions())
	if err != nil {
		b.Fatalf("New() error = %v", err)
	}
	return idx
}

func BenchmarkTokenize(b *testing.B) {
	text := "Alpha bravo, CHARLIE delta echo foxtrot golf hotel india juliet"
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		benchTokens = Tokenize(text)
	}
}

func BenchmarkNew(b *testing.B) {
	docs := benchmarkDocs(1000)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		idx, err := New(docs, DefaultOptions())
		if err != nil {
			b.Fatalf("New() error = %v", err)
		}
		_ = idx
	}
}

func BenchmarkSearch(b *testing.B) {
	idx := benchmarkIndex(b, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		benchResults = idx.Search("alpha delta golf", 10)
	}
}

func BenchmarkSearchParallel(b *testing.B) {
	idx := benchmarkIndex(b, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		var last []Result
		for pb.Next() {
			last = idx.Search("alpha delta golf", 10)
		}
		runtime.KeepAlive(last)
	})
}

func BenchmarkRerank(b *testing.B) {
	idx := benchmarkIndex(b, 1000)
	candidates := benchmarkDocs(100)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		benchResults = idx.Rerank("alpha delta golf", candidates, 10)
	}
}
