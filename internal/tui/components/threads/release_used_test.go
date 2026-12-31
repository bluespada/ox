package threads

import (
	"testing"

	"github.com/bluespada/ox/internal/tui/components/messages"
)

func TestShouldNotPanicWhenReleasingUsedButWorkerRenderedDoc(t *testing.T) {
	pane := New(Item{Kind: KindAssistant, Text: "hello world"})
	pane.SetViewport(0)
	transcript := pane.transcript()
	if len(transcript.rows) != 1 {
		t.Fatalf("rows = %d", len(transcript.rows))
	}
	item := transcript.rows[0]
	opt := transcript.opts(0)
	doc := markdownAt(&pane.docs, 0, item, opt)
	if doc == nil {
		t.Fatal("markdownAt returned nil")
	}
	// Render sets Content and builds the element; inside a frame the kit
	// renders via its worker, so the inline renderer stays nil.
	if rendered := messages.Render(doc, item, &transcript.colors, transcript.width, opt); rendered == nil {
		t.Fatal("Render returned nil")
	}
	if doc.Content == "" {
		t.Fatal("doc Content empty after Render, want used doc")
	}
	releaseDocs(pane.docs)
}
