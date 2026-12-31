package system_prompt

import (
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
)

func TestShouldWarnWhenRuntimeShared(t *testing.T) {
	snap := &Snapshot{CWD: "/work", SharedNote: "shared"}
	sel := &config.Selection{ProviderID: "p", ModelID: "m"}
	got := snap.Build(sel, "/bin/zsh", time.Now())
	if !strings.Contains(got, "shared runtime") {
		t.Fatalf("prompt missing shared-runtime warning: %s", got)
	}
}

func TestShouldNotWarnWhenRuntimeNotShared(t *testing.T) {
	snap := &Snapshot{CWD: "/work"}
	sel := &config.Selection{ProviderID: "p", ModelID: "m"}
	got := snap.Build(sel, "/bin/zsh", time.Now())
	if strings.Contains(got, "shared runtime") {
		t.Fatalf("prompt warns about sharing when not shared: %s", got)
	}
}
