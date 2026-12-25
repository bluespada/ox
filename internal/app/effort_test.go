package app

import (
	"bytes"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/config"
)

func TestShouldRejectUnknownEffortFlagAtStartup(t *testing.T) {
	env := setupConfig(t, `{}`, `{"providers":{"p":{"name":"P","baseUrl":"http://x","wireApi":"openai-completions","key":"k","models":{"m":{"name":"M"}}}}}`)
	var out, errOut bytes.Buffer
	err := run(t.Context(), Options{Model: "p/m", Effort: "bogus", Prompt: "hi"}, strings.NewReader(""), &out, &errOut, env.deps(nil, nil))
	if err == nil || !strings.Contains(err.Error(), "invalid effort") {
		t.Fatalf("run() error = %v, want invalid effort", err)
	}
}

func TestShouldLimitEffortsToModelConfiguration(t *testing.T) {
	env := setupConfig(t, `{"defaultModel":"test/m","defaultEffort":"high"}`, `{"providers":{"test":{"name":"Test","baseUrl":"http://ox.test","wireApi":"openai-completions","key":"sk","models":{"m":{"name":"M","efforts":["low","high"]}}}}}`)
	snapshot, err := config.LoadLayers(env.paths)
	if err != nil {
		t.Fatalf("LoadLayers() error = %v", err)
	}
	a := &App{opts: Options{Model: "test/m", Effort: "high"}, snapshot: snapshot}
	selected := &selection{model: snapshot.Models.Providers["test"].Models["m"]}
	if got := a.fitEffort(selected); got != "high" {
		t.Errorf("fitEffort(high) = %q, want high", got)
	}
	if got := a.modelEfforts(selected); len(got) != 2 || got[0] != "low" || got[1] != "high" {
		t.Errorf("modelEfforts() = %v, want [low high]", got)
	}
}
