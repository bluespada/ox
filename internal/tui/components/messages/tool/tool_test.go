package tool

import (
	"testing"

	"github.com/bluespada/ranch"
	uikit "github.com/bluespada/ranch-ui-kit"
	"github.com/bluespada/ranch-ui-kit/components"
	"github.com/bluespada/ranch/pkg/rentest"
)

type testHost struct {
	el ranch.Element
}

func (h testHost) Render() ranch.Element { return h.el }

func testColors() *uikit.Colors {
	return &uikit.Colors{
		Foreground: ranch.ColorHex("FFFFFF"),
		Background: ranch.ColorHex("000000"),
		Muted:      ranch.ColorHex("808080"),
		Danger:     ranch.ColorHex("FF0000"),
		Success:    ranch.ColorHex("00FF00"),
		Warning:    ranch.ColorHex("FFA500"),
		Dim:        ranch.ColorHex("404040"),
	}
}

func TestShouldListUniqueCodemodeFunctionsFromCode(t *testing.T) {
	code := "const s = \"read('x')\"; await edit_patch({}); await read('a'); await read('b'); x.write('c')"
	registry := NewRegistry()
	registry.Register("read", Renderer{})
	registry.Register("edit_patch", Renderer{})
	got := codemodeCalls(code, registry)
	want := []string{"edit_patch", "read"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("codemodeCalls = %v, want %v", got, want)
	}
}

func TestShouldDisplayCodemodeFunctionNamesInCamelCase(t *testing.T) {
	cases := map[string]string{
		"shell":        "Shell",
		"edit_patch":   "EditPatch",
		"tools_search": "ToolsSearch",
		"skills_read":  "SkillsRead",
	}
	for in, want := range cases {
		if got := DisplayCall(in); got != want {
			t.Fatalf("DisplayCall(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestShouldRenderToolHeaderWithCallsAndExpandHint(t *testing.T) {
	el := Render(Input{Name: "shell", Args: `{"command":"ls"}`}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if !h.WaitText("• Shell ls (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the collapsed tool header", h.Text())
	}
}

func TestShouldRenderToolHeaderWithCollapseHintWhenExpanded(t *testing.T) {
	el := Render(Input{Name: "shell", Args: `{"command":"ls"}`, Expanded: true}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 4})
	defer h.Close()

	if !h.WaitText("• Shell ls (ctrl+o to collapse)") || !h.WaitText("ls") {
		t.Fatalf("screen = %q, want the collapse hint and the raw arguments", h.Text())
	}
}

func TestShouldMarkFailedToolHeader(t *testing.T) {
	el := Render(Input{Name: "shell", Args: "false", Failed: true}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if !h.WaitText("• Shell failed (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the failed suffix", h.Text())
	}
}

func TestShouldPulseTheToolGlyphWhileRunningAndColorItByResult(t *testing.T) {
	colors := testColors()
	running := Render(Input{Name: "shell", Running: true}, colors).(components.MessageContent)
	if running.Finished || running.PrefixStyle != components.PrefixPulsating {
		t.Fatalf("running tool = %+v, want a pulsing unfinished prefix", running)
	}
	failed := Render(Input{Name: "shell", Failed: true}, colors).(components.MessageContent)
	if gutter, ok := failed.Prefix.(components.Gutter); !ok || gutter.Color != colors.Danger {
		t.Fatalf("failed tool prefix = %+v, want a Danger gutter", failed.Prefix)
	}
	done := Render(Input{Name: "shell"}, colors).(components.MessageContent)
	if gutter, ok := done.Prefix.(components.Gutter); !ok || gutter.Color != colors.Success {
		t.Fatalf("finished tool prefix = %+v, want a Success gutter", done.Prefix)
	}
}

func TestShouldRenderCodemodeCallsInTheToolRow(t *testing.T) {
	el := Render(Input{Name: "codemode", Args: "{\"code\":\"await read('a'); await shell('ls')\"}"}, testColors())
	h := rentest.Render(t, testHost{el: el}, rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if !h.WaitText("• Read, Shell (ctrl+o to expand)") {
		t.Fatalf("screen = %q, want the invoked codemode functions", h.Text())
	}
}

func TestShouldNameAnUnknownToolDirectly(t *testing.T) {
	cases := []struct {
		in   Input
		want string
	}{
		{Input{Name: "shell"}, "Shell"},
		{Input{Name: ""}, "Tool"},
		{Input{Name: "codemode", Args: "{}"}, "Codemode"},
	}
	for _, c := range cases {
		if got := Calls(c.in); got != c.want {
			t.Fatalf("Calls(%+v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestShouldListArgsAndResultInDetails(t *testing.T) {
	got := Details(Input{Args: "a", Text: "b"})
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("Details = %v, want [a b]", got)
	}
	if got := Details(Input{}); len(got) != 0 {
		t.Fatalf("Details(empty) = %v, want none", got)
	}
}
