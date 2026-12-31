package tool

import (
	"strings"
	"testing"

	"github.com/bluespada/ranch/pkg/rentest"
)

func expandedScreen(t *testing.T, name, args, result string) string {
	t.Helper()
	el := Render(Input{Name: name, Args: args, Text: result, Expanded: true}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 12})
	defer h.Close()
	if !h.WaitText("(ctrl+o to collapse)") {
		t.Fatalf("screen = %q, want an expanded tool row", h.Text())
	}
	return h.Text()
}

func TestShouldNumberLinesWhenReadResultExpanded(t *testing.T) {
	screen := expandedScreen(t, "read", `{"path":"a.go"}`, "alpha\nbeta")
	if !strings.Contains(screen, " 1 alpha") || !strings.Contains(screen, " 2 beta") {
		t.Fatalf("screen = %q, want line numbers 1 and 2 before the lines", screen)
	}
}

func TestShouldStartLineNumbersAtOffsetWhenReadResultExpanded(t *testing.T) {
	screen := expandedScreen(t, "read", `{"path":"a.go","offset":10}`, "ten\neleven")
	if !strings.Contains(screen, " 10 ten") || !strings.Contains(screen, " 11 eleven") {
		t.Fatalf("screen = %q, want line numbers starting at the offset", screen)
	}
}

func TestShouldMarkAddedLinesWhenWriteResultExpanded(t *testing.T) {
	screen := expandedScreen(t, "write", `{"path":"a.go","content":"one\ntwo"}`, "wrote 7 bytes to a.go")
	if !strings.Contains(screen, " +one") || !strings.Contains(screen, " +two") {
		t.Fatalf("screen = %q, want added lines prefixed with +", screen)
	}
}

func TestShouldMarkRemovedAndAddedLinesWhenEditResultExpanded(t *testing.T) {
	screen := expandedScreen(t, "edit", `{"path":"a.go","oldText":"old","newText":"new"}`, "edited a.go")
	if !strings.Contains(screen, " -old") || !strings.Contains(screen, " +new") {
		t.Fatalf("screen = %q, want removed and added lines", screen)
	}
}

func TestShouldDrawStdoutAndExitCodeWhenShellResultExpanded(t *testing.T) {
	screen := expandedScreen(t, "shell", `{"command":"false"}`, `{"stdout":"out","stderr":"err","exitCode":1,"running":false}`)
	if !strings.Contains(screen, " out") || !strings.Contains(screen, " err") || !strings.Contains(screen, " exit 1") {
		t.Fatalf("screen = %q, want stdout, stderr, and the exit code", screen)
	}
}

func TestShouldDrawRunningLabelWhenShellResultStillRuns(t *testing.T) {
	screen := expandedScreen(t, "shell", `{"command":"sleep"}`, `{"stdout":"","stderr":"","running":true}`)
	if !strings.Contains(screen, " running") {
		t.Fatalf("screen = %q, want the running label for a background command", screen)
	}
}

func TestShouldDrawSkillNamesAndDescriptionsWhenSearchResultExpanded(t *testing.T) {
	screen := expandedScreen(t, "skills_search", `{"query":"git"}`, `[{"name":"git-commit","description":"commit changes","path":"/x/SKILL.md"}]`)
	if !strings.Contains(screen, " git-commit commit changes") {
		t.Fatalf("screen = %q, want the skill name and description", screen)
	}
}

func TestShouldDrawScriptSourceAndOutputWhenCodemodeResultExpanded(t *testing.T) {
	screen := expandedScreen(t, "codemode", `{"code":"1 + 1","status":"calc"}`, "2")
	if strings.Contains(screen, " 1 + 1") {
		t.Fatalf("screen = %q, want the script source left out of the body", screen)
	}
	if !strings.Contains(screen, " 2") {
		t.Fatalf("screen = %q, want the script output", screen)
	}
}
func TestShouldDrawToolsSearchHitsWhenResultExpanded(t *testing.T) {
	var result string
	for i, name := range []string{"read", "write", "edit", "shell", "skills_read", "tools_search"} {
		if i > 0 {
			result += ","
		}
		result += `{"name":"` + name + `","call":"` + name + `(x)"}`
	}
	screen := expandedScreen(t, "tools_search", `{"query":"read"}`, "["+result+"]")
	if !strings.Contains(screen, " read read(x)") || !strings.Contains(screen, "... 2 tools") {
		t.Fatalf("screen = %q, want the first hits and the hidden-tools marker", screen)
	}
	if strings.Contains(screen, "skills_read(x)") {
		t.Fatalf("screen = %q, want hits past four lines hidden", screen)
	}
}
