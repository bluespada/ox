package threads

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldKeepTheTranscriptExtentWhenATurnCommits(t *testing.T) {
	pane := New(Item{Kind: KindTool, Name: "read", Text: "stored"})
	pane.SetViewport(2)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 2})
	defer h.Close()
	if !h.WaitText("Ran Read") {
		t.Fatalf("screen = %q, want the stored row", h.Text())
	}

	pane.StartTool("shell", "ls")
	if !h.WaitText("Ran Shell") {
		t.Fatalf("screen = %q, want the streamed tool row", h.Text())
	}
	if !h.WaitFor(func() bool { return pane.extent.Load() > 2 }) {
		t.Fatalf("extent = %d, want the transcript taller than the viewport", pane.extent.Load())
	}
	extent := pane.extent.Load()
	offset := pane.offset.Get()

	pane.Commit()
	h.Wait()

	if got := pane.extent.Load(); got != extent {
		t.Fatalf("extent after commit = %d, want %d kept", got, extent)
	}
	if got := pane.offset.Get(); got != offset {
		t.Fatalf("offset after commit = %d, want %d kept", got, offset)
	}
}

func TestShouldKeepTheCommittedRowTextWhenATurnCommits(t *testing.T) {
	pane := New(Item{Kind: KindTool, Name: "read", Text: "stored"})
	pane.SetViewport(2)
	h := rentest.Render(t, pane, rentest.Size{Width: 40, Height: 2})
	defer h.Close()
	if !h.WaitText("Ran Read") {
		t.Fatalf("screen = %q, want the stored row", h.Text())
	}
	pane.StartTool("shell", "ls")
	if !h.WaitText("Ran Shell") {
		t.Fatalf("screen = %q, want the streamed tool row", h.Text())
	}

	pane.Commit()
	h.Wait()

	if !strings.Contains(h.Text(), "Ran Shell") {
		t.Fatalf("screen after commit = %q, want the tool row still drawn", h.Text())
	}
}
