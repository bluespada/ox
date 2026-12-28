package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
)

func writePromptFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestShouldBuildSystemPromptWithContextAndSkills(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	writePromptFile(t, filepath.Join(home, ".ox", "AGENTS.md"), "global rules")
	writePromptFile(t, filepath.Join(cwd, "AGENTS.md"), "project rules")
	writePromptFile(t, filepath.Join(cwd, ".agents", "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: alpha skill\n---\nbody")

	snapshot, err := buildPromptSnapshot(home, cwd)
	if err != nil {
		t.Fatalf("buildPromptSnapshot() error = %v", err)
	}
	sel := config.Selection{ProviderID: "openai", ModelID: "gpt-5"}
	got := snapshot.build(&sel, "/bin/zsh", time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC))
	for _, want := range []string{
		"<system>",
		"codemode",
		"tools_search",
		"global rules",
		"project rules",
		"alpha: alpha skill",
		"cwd: " + cwd,
		"provider: openai",
		"model: gpt-5",
		"shell: zsh",
		"date: 2026-12-26",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("system prompt missing %q\n%s", want, got)
		}
	}
}
