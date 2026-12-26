package transcript

import (
	"fmt"
	"strings"
	"testing"

	"github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"

	"github.com/bluespada/ox/internal/tui/state"
)

func settledStore() *state.Store {
	store := state.New(state.State{})
	state.AddEntry(store, state.Entry{Role: state.RoleUser, Text: "question"})
	for i := range 12 {
		state.AddEntry(store, state.Entry{
			Role: state.RoleAssistant,
			Text: fmt.Sprintf("answer %d\n\n- item a\n- item b\n\n```go\nfunc f%d() {}\n```", i, i),
		})
	}
	return store
}

func BenchmarkRenderSettledTranscript(b *testing.B) {
	store := settledStore()
	c := New(store, nil)
	b.ReportAllocs()
	for b.Loop() {
		_ = c.Render()
	}
}

func BenchmarkRenderStreamingTranscript(b *testing.B) {
	store := state.New(state.State{})
	state.AddEntry(store, state.Entry{Role: state.RoleUser, Text: "question"})
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: strings.Repeat("streaming text ", 20), Pending: true})
	c := New(store, nil)
	b.ReportAllocs()
	for b.Loop() {
		_ = c.Render()
	}
}

func BenchmarkAssistantRowRebuild(b *testing.B) {
	colors := uikit.UseColors()
	entry := state.Entry{
		Role: state.RoleAssistant,
		Text: "answer\n\n- item a\n- item b\n\n```go\nfunc f() {}\n```",
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = rowFor(entry, &components.Markdown{Content: entry.Text, Style: colors.MarkdownStyle()}, colors, 80, 0, true)
	}
}

// BenchmarkRenderPerStreamFrame measures the frame a streaming delta triggers:
// the newest entry changes every frame, so its row cannot be reused from the
// height cache and the markdown is re-rendered.
func BenchmarkRenderPerStreamFrame(b *testing.B) {
	store := state.New(state.State{})
	state.AddEntry(store, state.Entry{Role: state.RoleUser, Text: "question"})
	state.AddEntry(store, state.Entry{Role: state.RoleAssistant, Text: "start ", Pending: true})
	c := New(store, nil)
	b.ReportAllocs()
	for b.Loop() {
		state.AssistantDelta(store, "chunk ")
		_ = c.Render()
	}
}
