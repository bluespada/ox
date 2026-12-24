package app

import (
	"testing"

	"github.com/bluespada/ox/internal/config"
	"github.com/bluespada/ox/internal/tui/state"
)

func BenchmarkModelCommandSwitch(b *testing.B) {
	a := &App{}
	a.snapshot = &config.Snapshot{Models: &config.Models{Providers: map[string]config.Provider{
		"test": {Models: map[string]config.Model{"m": {}, "m2": {}}},
	}}}
	store := state.New(state.State{})
	c := newTurnController(b.Context(), a, store)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = c.SetModel("test/m2")
		if got := store.Get().Status.Model; got != "test/m2" {
			b.Fatalf("status model = %q, want test/m2", got)
		}
	}
}
