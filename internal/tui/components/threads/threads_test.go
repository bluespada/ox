package threads

import (
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func TestShouldRenderUserMessageAssistantMarkdownAndToolRows(t *testing.T) {
	pane := New(
		Item{Kind: KindUser, Text: "hi"},
		Item{Kind: KindAssistant, Text: "## response"},
		Item{Kind: KindTool, Name: "read", Text: "main.go"},
	)
	h := rentest.Render(t, pane, rentest.Size{Width: 80, Height: 24})
	defer h.Close()

	if !h.WaitText("hi") || !h.WaitText("read main.go") || !h.WaitText("response") {
		t.Fatalf("screen = %q, want user, tool, and assistant rows", h.Text())
	}
}
