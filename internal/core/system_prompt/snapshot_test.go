package system_prompt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/config"
)

func writeSnapshotFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestShouldBuildSnapshotWithGlobalProjectAndSkills(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	writeSnapshotFile(t, filepath.Join(home, ".ox", "AGENTS.md"), "global rules")
	writeSnapshotFile(t, filepath.Join(cwd, "AGENTS.md"), "project rules")
	writeSnapshotFile(t, filepath.Join(cwd, ".agents", "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: alpha skill\n---\nbody")

	snapshot, err := BuildSnapshot(home, cwd)
	if err != nil {
		t.Fatalf("BuildSnapshot() error = %v", err)
	}
	if snapshot.CWD != cwd {
		t.Fatalf("snapshot CWD = %q, want %q", snapshot.CWD, cwd)
	}
	if len(snapshot.Global) != 1 || snapshot.Global[0].Body != "global rules" {
		t.Fatalf("global = %+v, want one global rules file", snapshot.Global)
	}
	if len(snapshot.Project) != 1 || snapshot.Project[0].Body != "project rules" {
		t.Fatalf("project = %+v, want one project rules file", snapshot.Project)
	}
	if len(snapshot.Skills) != 1 || snapshot.Skills[0].Name != "alpha" {
		t.Fatalf("skills = %+v, want one alpha skill", snapshot.Skills)
	}
	if snapshot.Registry == nil {
		t.Fatal("snapshot Registry = nil, want warmed registry")
	}
}

func TestShouldBuildSystemPromptWithContextSkillsAndEnvironment(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	writeSnapshotFile(t, filepath.Join(home, ".ox", "AGENTS.md"), "global rules")
	writeSnapshotFile(t, filepath.Join(cwd, "AGENTS.md"), "project rules")
	writeSnapshotFile(t, filepath.Join(cwd, ".agents", "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: alpha skill\n---\nbody")

	snapshot, err := BuildSnapshot(home, cwd)
	if err != nil {
		t.Fatalf("BuildSnapshot() error = %v", err)
	}
	sel := config.Selection{ProviderID: "openai", ModelID: "gpt-5"}
	got := snapshot.Build(&sel, "/bin/zsh", time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC))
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

// Every built-in in internal/tools is advertised, so their names appear as
// available-function-call entries alongside tools_search.
func TestShouldAdvertiseBuiltinFunctionsInSystemPrompt(t *testing.T) {
	snapshot, err := BuildSnapshot(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatalf("BuildSnapshot() error = %v", err)
	}
	sel := config.Selection{ProviderID: "openai", ModelID: "gpt-5"}
	got := snapshot.Build(&sel, "/bin/zsh", time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC))
	if !strings.Contains(got, "tools_search") {
		t.Fatalf("prompt missing tools_search\n%s", got)
	}
	for _, name := range []string{"read", "write", "edit", "edit_patch", "find", "grep", "shell", "shell_output", "shell_kill", "skills_search", "skills_read"} {
		if !strings.Contains(got, "available-function-call name=\""+name+"\"") {
			t.Fatalf("prompt missing advertised %s\n%s", name, got)
		}
	}
}

func TestShouldBuildEmptySnapshotWhenNoFilesExist(t *testing.T) {
	snapshot, err := BuildSnapshot(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatalf("BuildSnapshot() error = %v", err)
	}
	if len(snapshot.Global) != 0 || len(snapshot.Project) != 0 || len(snapshot.Skills) != 0 {
		t.Fatalf("snapshot = %+v, want no files and no skills", snapshot)
	}
}
