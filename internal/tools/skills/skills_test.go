package skills

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	skillcore "github.com/bluespada/ox/internal/core/skills"
)

func testSkillRegistry(t *testing.T) *skillcore.Registry {
	t.Helper()
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "alpha")
	if err := os.MkdirAll(skillDir, 0o700); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	content := "---\nname: alpha\ndescription: Alpha skill for testing\n---\n# Alpha\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	registry := skillcore.New()
	registry.Load(dir)
	return registry
}

func TestShouldReturnMatchingSkillWhenSkillsSearchCalled(t *testing.T) {
	tool := New(testSkillRegistry(t))[0]

	result, err := tool.Call(context.Background(), json.RawMessage(`{"query":"alpha skill"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	matches, ok := result.([]SearchResult)
	if !ok || len(matches) != 1 || matches[0].Name != "alpha" {
		t.Fatalf("Call() = %#v, want one alpha match", result)
	}
}

func TestShouldReturnSkillContentWhenSkillsReadCalled(t *testing.T) {
	tool := New(testSkillRegistry(t))[1]

	result, err := tool.Call(context.Background(), json.RawMessage(`{"name":"alpha"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	content, ok := result.(string)
	if !ok || !strings.Contains(content, "# Alpha") {
		t.Fatalf("Call() = %#v, want skill content", result)
	}
}

func TestShouldRejectUnknownSkillWhenSkillsReadCalled(t *testing.T) {
	tool := New(testSkillRegistry(t))[1]

	_, err := tool.Call(context.Background(), json.RawMessage(`{"name":"missing"}`))
	if err == nil || !strings.Contains(err.Error(), "unknown skill") {
		t.Fatalf("Call() error = %v, want unknown skill error", err)
	}
}
