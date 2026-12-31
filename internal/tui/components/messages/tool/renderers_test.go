package tool

import (
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func renderedHeader(t *testing.T, name, args string) string {
	t.Helper()
	el := Render(Input{Name: name, Args: args}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()
	if !waitText(t, h, "(ctrl+o to expand)") {
		t.Fatalf("screen = %q, want a tool header", h.Text())
	}
	return collapseSpaces(h.Text())
}

func TestShouldRenderReadWithPathWhenCallHasNoRange(t *testing.T) {
	got := renderedHeader(t, "read", `{"path":"main.go"}`)
	if got != "• Read main.go (ctrl+o to expand)\n" {
		t.Fatalf("screen = %q, want the read header with the path", got)
	}
}

func TestShouldRenderReadWithRangeWhenCallPagesLines(t *testing.T) {
	got := renderedHeader(t, "read", `{"path":"main.go","offset":10,"limit":5}`)
	if got != "• Read main.go:10-14 (ctrl+o to expand)\n" {
		t.Fatalf("screen = %q, want the read header with the line range", got)
	}
}

func TestShouldRenderReadWithOpenRangeWhenOnlyOffsetSet(t *testing.T) {
	got := renderedHeader(t, "read", `{"path":"main.go","offset":10}`)
	if got != "• Read main.go:10- (ctrl+o to expand)\n" {
		t.Fatalf("screen = %q, want an open-ended line range", got)
	}
}

func TestShouldFallBackToDisplayNameWhenReadHasNoPath(t *testing.T) {
	got := renderedHeader(t, "read", `{}`)
	if got != "• Read (ctrl+o to expand)\n" {
		t.Fatalf("screen = %q, want the generic Read display name", got)
	}
}

func TestShouldRenderWriteWithPathWhenCallSucceeds(t *testing.T) {
	got := renderedHeader(t, "write", `{"path":"out.txt","content":"x"}`)
	if got != "• Write out.txt (ctrl+o to expand)\n" {
		t.Fatalf("screen = %q, want the write header with the path", got)
	}
}

func TestShouldRenderEditWithPathWhenCallReplacesText(t *testing.T) {
	got := renderedHeader(t, "edit", `{"path":"note.txt","oldText":"a","newText":"b"}`)
	if got != "• Edit note.txt (ctrl+o to expand)\n" {
		t.Fatalf("screen = %q, want the edit header with the path", got)
	}
}

func TestShouldRenderEditPatchWhenCallCarriesPatch(t *testing.T) {
	got := renderedHeader(t, "edit_patch", `{"path":"note.txt","patch":"@@ -1 +1 @@"}`)
	if got != "• EditPatch note.txt (ctrl+o to expand)\n" {
		t.Fatalf("screen = %q, want the edit patch header", got)
	}
}

func TestShouldRenderShellWithCommandWhenCallHasOne(t *testing.T) {
	got := renderedHeader(t, "shell", `{"command":"ls -la"}`)
	if got != "• Shell ls -la (ctrl+o to expand)\n" {
		t.Fatalf("screen = %q, want the shell header with the command", got)
	}
}

func TestShouldCollapseNewlinesWhenShellCommandIsMultiline(t *testing.T) {
	got := renderedHeader(t, "shell", `{"command":"echo a\necho b"}`)
	if got != "• Shell echo a echo b (ctrl+o to expand)\n" {
		t.Fatalf("screen = %q, want the command collapsed to one line", got)
	}
}

func TestShouldRenderShellOutputWithIDWhenCallNamesOne(t *testing.T) {
	got := renderedHeader(t, "shell_output", `{"id":"1"}`)
	if got != "• ShellOutput 1 (ctrl+o to expand)\n" {
		t.Fatalf("screen = %q, want the shell output header", got)
	}
}

func TestShouldRenderSkillsSearchWithQueryWhenCallHasOne(t *testing.T) {
	got := renderedHeader(t, "skills_search", `{"query":"commit"}`)
	if got != "• SkillsSearch commit (ctrl+o to expand)\n" {
		t.Fatalf("screen = %q, want the skills search header", got)
	}
}

func TestShouldRenderSkillsReadWithNameWhenCallHasOne(t *testing.T) {
	got := renderedHeader(t, "skills_read", `{"name":"git-commit"}`)
	if got != "• SkillsRead git-commit (ctrl+o to expand)\n" {
		t.Fatalf("screen = %q, want the skills read header", got)
	}
}
func TestShouldRenderToolsSearchWithQueryWhenCallHasOne(t *testing.T) {
	got := renderedHeader(t, "tools_search", `{"query":"read file"}`)
	if got != "• ToolsSearch read file (ctrl+o to expand)\n" {
		t.Fatalf("screen = %q, want the tools search header", got)
	}
}
