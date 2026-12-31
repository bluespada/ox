package statusline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bluespada/ranch"
	"github.com/bluespada/ranch/pkg/rentest"

	"github.com/bluespada/ox/internal/protocol"
	tuistate "github.com/bluespada/ox/internal/tui/state"
)

func withStores(t *testing.T) {
	t.Helper()
	previousUI := tuistate.UI.Get()
	previousOverlay := tuistate.StatusOverlay.Get()
	previousUsage := tuistate.Usage.Get()
	t.Cleanup(func() {
		tuistate.UI.Set(previousUI)
		tuistate.StatusOverlay.Set(previousOverlay)
		tuistate.Usage.Set(previousUsage)
	})
}

func TestShouldCoverAndRevealTheStatusLine(t *testing.T) {
	withStores(t)
	tuistate.UI.Set(tuistate.UIState{Model: "openai/gpt", CWD: "/work"})

	line := New()
	h := rentest.Render(t, line, rentest.Size{Width: 40, Height: 2})
	defer h.Close()
	if !h.WaitText("openai/gpt") {
		t.Fatalf("screen = %q, want the status line", h.Text())
	}

	SetOverlay(ranch.Text{Child: "hint row"})
	if !Covered() {
		t.Fatal("Covered() = false, want true after SetOverlay")
	}
	if !h.WaitText("hint row") {
		t.Fatalf("screen = %q, want the overlay element in place of the status line", h.Text())
	}
	if strings.Contains(h.Text(), "openai/gpt") {
		t.Fatalf("screen = %q, want the status line hidden while covered", h.Text())
	}

	ClearOverlay()
	if Covered() {
		t.Fatal("Covered() = true, want false after ClearOverlay")
	}
	if !h.WaitText("openai/gpt") {
		t.Fatalf("screen = %q, want the status line back", h.Text())
	}
}

func TestShouldBumpTheOverlayVersionOnEverySetAndClear(t *testing.T) {
	withStores(t)
	tuistate.StatusOverlay.Set(tuistate.OverlayState{})

	SetOverlay(ranch.Text{Child: "one"})
	first := tuistate.StatusOverlay.Get().Version
	SetOverlay(ranch.Text{Child: "two"})
	second := tuistate.StatusOverlay.Get().Version
	ClearOverlay()
	third := tuistate.StatusOverlay.Get().Version

	if first != 1 {
		t.Fatalf("Version after first SetOverlay = %d, want 1", first)
	}
	if second != 2 {
		t.Fatalf("Version after second SetOverlay = %d, want 2", second)
	}
	if third != 3 {
		t.Fatalf("Version after ClearOverlay = %d, want 3", third)
	}
}

func TestShouldShowModelEffortAndShortCWDOnTheTopRow(t *testing.T) {
	withStores(t)
	tuistate.UI.Set(tuistate.UIState{Model: "openai/gpt", Effort: "high", CWD: "/work"})

	h := rentest.Render(t, New(), rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	for _, want := range []string{"openai/gpt", "high", "/work"} {
		if !h.WaitText(want) {
			t.Fatalf("screen = %q, want %q on the top row", h.Text(), want)
		}
	}
}

func TestShouldShowContextTokensCacheTurnsAndCostOnTheBottomRow(t *testing.T) {
	withStores(t)
	tuistate.Usage.Set(protocol.UsageState{
		Session: protocol.Usage{
			Input: 102000, Output: 808, CacheRead: 300, CacheWrite: 0,
			Cost: &protocol.Cost{Total: 4.2},
		},
		ContextUsed:   45000,
		ContextWindow: 200000,
		Turns:         7,
	})

	h := rentest.Render(t, New(), rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	for _, want := range []string{"45K/200K (22%)", "↑102K ↓808", "⇄ 0%", "T7", "$4.20"} {
		if !h.WaitText(want) {
			t.Fatalf("screen = %q, want metric %q", h.Text(), want)
		}
	}
	if !h.WaitText("·") {
		t.Fatalf("screen = %q, want middot separators between metrics", h.Text())
	}
}

func TestShouldRenderZeroCostWhenSessionHasNoUsage(t *testing.T) {
	withStores(t)
	tuistate.Usage.Set(protocol.UsageState{})

	h := rentest.Render(t, New(), rentest.Size{Width: 60, Height: 2})
	defer h.Close()

	if !h.WaitText("$0.0") {
		t.Fatalf("screen = %q, want the empty cost placeholder $0.0", h.Text())
	}
	if strings.Contains(h.Text(), "·") {
		t.Fatalf("screen = %q, want no separator when only cost renders", h.Text())
	}
}

func TestShouldFoldCWDUnderHomeToTildeWhenShortCWDCalled(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("home directory unavailable")
	}
	under := filepath.Join(home, "projects", "ox")

	if got := shortCWD(under); got != "~"+string(filepath.Separator)+"projects"+string(filepath.Separator)+"ox" {
		t.Fatalf("shortCWD(%q) = %q, want ~/projects/ox", under, got)
	}
	if got := shortCWD(home); got != "~" {
		t.Fatalf("shortCWD(home) = %q, want ~", got)
	}
}

func TestShouldLeavePathAbsoluteWhenOutsideHome(t *testing.T) {
	if got := shortCWD("/srv/data"); got != "/srv/data" {
		t.Fatalf("shortCWD(/srv/data) = %q, want /srv/data", got)
	}
}

func TestShouldLeaveEmptyCWDEmpty(t *testing.T) {
	if got := shortCWD(""); got != "" {
		t.Fatalf("shortCWD(\"\") = %q, want empty", got)
	}
}

func TestShouldFoldHomeRelativePathsWhenFoldHomeCalled(t *testing.T) {
	cases := []struct {
		name string
		cwd  string
		home string
		want string
	}{
		{"inside home", filepath.Join(string(filepath.Separator), "home", "me", "projects", "ox"), "/home/me", filepath.Join("~", "projects", "ox")},
		{"home itself", "/home/me", "/home/me", "~"},
		{"outside home", "/srv/data", "/home/me", "/srv/data"},
		{"sibling prefix", "/home/me-other/x", "/home/me", "/home/me-other/x"},
		{"empty cwd", "", "/home/me", ""},
		{"empty home", "/home/me/x", "", "/home/me/x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := foldHome(tc.cwd, tc.home); got != tc.want {
				t.Fatalf("foldHome(%q, %q) = %q, want %q", tc.cwd, tc.home, got, tc.want)
			}
		})
	}
}

func BenchmarkShortCWD(b *testing.B) {
	home := "/home/me"
	cwd := filepath.Join(home, "projects", "ox")
	b.ReportAllocs()
	for b.Loop() {
		if foldHome(cwd, home) == "" {
			b.Fatal("foldHome returned empty")
		}
	}
}
