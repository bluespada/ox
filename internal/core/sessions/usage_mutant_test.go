package sessions

import (
	"context"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/protocol"
)

// These mutants each change one branch of the usage totals path and confirm a
// test observes it: the totals survive compaction, reset context, count turns,
// and keep cost apart from a nil price.

func TestShouldKeepSessionSpendWhenCompactionDropsTheOnlyUsageEntry(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	usageTurn(t, store, &protocol.Usage{Input: 11, Output: 3, CacheRead: 4, TotalTokens: 18})
	long := strings.Repeat("a", 4000)
	message := protocol.Message{Role: protocol.RoleUser, Text: long}
	if _, err := store.AppendMessage(&message, &MessageMeta{}); err != nil {
		t.Fatalf("AppendMessage() error = %v", err)
	}
	if _, err := store.Compact(context.Background(), 1, &fixedSummarizer{text: "summary"}); err != nil {
		t.Fatalf("Compact() error = %v", err)
	}

	got := store.UsageTotals()
	if got.Session.Input != 11 || got.Session.Output != 3 || got.Session.CacheRead != 4 || got.Session.TotalTokens != 18 {
		t.Fatalf("session usage after compaction = %+v, want spend kept", got.Session)
	}
}

func TestShouldReportContextFromTheLastActiveUsageOnly(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	usageTurn(t, store, &protocol.Usage{Input: 100, Output: 90, CacheRead: 50, CacheWrite: 7})
	usageTurn(t, store, &protocol.Usage{Input: 30, Output: 5, CacheRead: 2, CacheWrite: 0})

	if got := store.UsageTotals().ContextUsed; got != 32 {
		t.Fatalf("ContextUsed = %d, want 32 (newest input+cache only)", got)
	}
}

func TestShouldKeepCostNilWhenNoEntryCarriedAPrice(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	usageTurn(t, store, &protocol.Usage{Input: 5, Output: 1, TotalTokens: 6})

	if got := store.UsageTotals().Session.Cost; got != nil {
		t.Fatalf("Cost = %+v, want nil when no response had a price", got)
	}
}

func TestShouldRecordCostOnlyWhenAnEntryCarriesOne(t *testing.T) {
	store, err := CreateStore(t.TempDir(), "/work/proj", testOptions())
	if err != nil {
		t.Fatalf("CreateStore() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	usageTurn(t, store, &protocol.Usage{Input: 5, Output: 1, TotalTokens: 6})
	usageTurn(t, store, &protocol.Usage{Input: 5, Output: 1, Cost: &protocol.Cost{Total: 0.75}})

	got := store.UsageTotals().Session.Cost
	if got == nil || got.Total != 0.75 {
		t.Fatalf("Cost = %+v, want total 0.75", got)
	}
}

func BenchmarkUsageTotals(b *testing.B) {
	store, err := CreateStore(b.TempDir(), "/work/proj", testOptions())
	if err != nil {
		b.Fatalf("CreateStore() error = %v", err)
	}
	b.Cleanup(func() { _ = store.Close() })
	usage := &protocol.Usage{Input: 10, Output: 2, CacheRead: 1, TotalTokens: 13, Cost: &protocol.Cost{Total: 0.01}}
	for range 50 {
		user := protocol.Message{Role: protocol.RoleUser, Text: "q"}
		if _, err := store.AppendMessage(&user, &MessageMeta{}); err != nil {
			b.Fatal(err)
		}
		assistant := protocol.Message{Role: protocol.RoleAssistant, Text: "a"}
		if _, err := store.AppendMessage(&assistant, &MessageMeta{Usage: usage}); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if store.UsageTotals().Turns == 0 {
			b.Fatal("UsageTotals() = zero turns")
		}
	}
}
