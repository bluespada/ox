package system_prompt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
}

func TestShouldLoadGlobalInstructionsWhenPresent(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".ox", "AGENTS.md")
	writeFile(t, path, "\nGlobal instructions.\n")

	got, err := LoadGlobalInstructions(home)
	if err != nil {
		t.Fatalf("LoadGlobalInstructions error: %v", err)
	}
	want := []File{{Path: path, Body: "Global instructions."}}
	if len(got) != 1 || got[0] != want[0] {
		t.Errorf("LoadGlobalInstructions() = %#v, want %#v", got, want)
	}
}

func TestShouldReturnNilGlobalInstructionsWhenMissing(t *testing.T) {
	got, err := LoadGlobalInstructions(t.TempDir())
	if err != nil {
		t.Fatalf("LoadGlobalInstructions error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("LoadGlobalInstructions() = %#v, want none", got)
	}
}

func TestShouldLoadProjectInstructionsFromRootToCWDWhenInRepository(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}
	writeFile(t, filepath.Join(root, "AGENTS.md"), "Root agents.")
	writeFile(t, filepath.Join(root, "CLAUDE.md"), "Root claude.")
	writeFile(t, filepath.Join(root, "GEMINI.md"), "Root gemini.")
	cwd := filepath.Join(root, "pkg")
	writeFile(t, filepath.Join(cwd, "AGENTS.md"), "Pkg agents.")
	writeFile(t, filepath.Join(cwd, "GEMINI.md"), "Pkg gemini.")

	got, err := LoadProjectInstructions(cwd)
	if err != nil {
		t.Fatalf("LoadProjectInstructions error: %v", err)
	}
	want := []File{
		{Path: filepath.Join(root, "AGENTS.md"), Body: "Root agents."},
		{Path: filepath.Join(root, "CLAUDE.md"), Body: "Root claude."},
		{Path: filepath.Join(root, "GEMINI.md"), Body: "Root gemini."},
		{Path: filepath.Join(cwd, "AGENTS.md"), Body: "Pkg agents."},
		{Path: filepath.Join(cwd, "GEMINI.md"), Body: "Pkg gemini."},
	}
	if len(got) != len(want) {
		t.Fatalf("LoadProjectInstructions() = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("file %d = %#v, want %#v", i, got[i], want[i])
		}
	}
}

func TestShouldLoadCWDInstructionsWhenNoGitRoot(t *testing.T) {
	cwd := t.TempDir()
	writeFile(t, filepath.Join(cwd, "AGENTS.md"), "Agents.")

	got, err := LoadProjectInstructions(cwd)
	if err != nil {
		t.Fatalf("LoadProjectInstructions error: %v", err)
	}
	if len(got) != 1 || got[0].Body != "Agents." {
		t.Errorf("LoadProjectInstructions() = %#v, want one AGENTS.md", got)
	}
}

func TestShouldTruncateLongInstructionWhenOverLimit(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".ox", "AGENTS.md")
	long := strings.Repeat("a", MaxContextFileChars+1)
	writeFile(t, path, long)

	got, err := LoadGlobalInstructions(home)
	if err != nil {
		t.Fatalf("LoadGlobalInstructions error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("LoadGlobalInstructions() = %#v, want one file", got)
	}
	want := strings.Repeat("a", MaxContextFileChars) + "\n…[truncated; full file: " + path + "]"
	if got[0].Body != want {
		t.Errorf("body = %q, want truncated body", got[0].Body)
	}
}
