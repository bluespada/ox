package threads

import (
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldRetainOnlyTheTrailingRowsWhenTheTranscriptExceedsTheWindow(t *testing.T) {
	items := make([]Item, docRetain+40)
	for i := range items {
		items[i] = Item{Kind: KindAssistant, Text: "row"}
	}
	pane := New(items...)
	pane.SetViewport(20)
	h := rentest.Render(t, pane, rentest.Size{Width: 60, Height: 20})
	h.Wait()
	h.Close()

	if _, built := pane.rows.Slots(); built != docRetain {
		t.Fatalf("built slots = %d, want %d", built, docRetain)
	}
	live := 0
	for _, d := range pane.docs {
		if d != nil {
			live++
		}
	}
	if live != docRetain {
		t.Fatalf("live docs = %d, want %d", live, docRetain)
	}
	if pane.docs[0] != nil {
		t.Fatal("an old row kept a markdown renderer inside the retained window")
	}
}

func TestShouldDropTheOldRowsRendererWhenTheTranscriptGrowsPastTheWindow(t *testing.T) {
	items := make([]Item, 4)
	for i := range items {
		items[i] = Item{Kind: KindAssistant, Text: "row"}
	}
	pane := New(items...)
	pane.SetViewport(20)
	h := rentest.Render(t, pane, rentest.Size{Width: 60, Height: 20})
	if !h.WaitFor(func() bool { return len(pane.docs) > 0 && pane.docs[0] != nil }) {
		h.Close()
		t.Fatal("the first row never got a renderer")
	}

	before := pane.extent.Load()
	for i := 0; i < docRetain; i++ {
		pane.Append(Item{Kind: KindAssistant, Text: "later"})
	}
	if !h.WaitFor(func() bool { return pane.extent.Load() > before }) {
		h.Close()
		t.Fatal("the transcript extent never grew after the appends")
	}
	want := 2*(len(items)+docRetain-1) + 1
	if !h.WaitFor(func() bool { return pane.extent.Load() == int64(want) }) {
		h.Close()
		t.Fatalf("extent = %d, want the full transcript measured at %d", pane.extent.Load(), want)
	}
	h.Close()

	if pane.docs[0] != nil {
		t.Fatal("the first row kept its renderer after falling out of the retained window")
	}
	if got := pane.rows.Get(0); got != nil {
		t.Fatal("the first row kept its built element after falling out of the retained window")
	}
}

func TestShouldNotAllocateAMarkdownRendererForAToolRow(t *testing.T) {
	pane := New(Item{Kind: KindTool, Name: "read", Text: "body"})
	pane.SetViewport(10)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 10})
	h.Wait()
	h.Close()

	if len(pane.docs) > 0 && pane.docs[0] != nil {
		t.Fatal("a tool row allocated a markdown renderer")
	}
}
