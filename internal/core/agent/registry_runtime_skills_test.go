package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bluespada/ox/internal/core/system_prompt"
)

func TestShouldExposeSkillsFunctionsThroughRuntimeBorrow(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	writePromptFile(t, filepath.Join(cwd, ".agents", "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: alpha skill\n---\nskill body")

	snapshot, err := system_prompt.BuildSnapshot(home, cwd)
	if err != nil {
		t.Fatalf("system_prompt.BuildSnapshot() error = %v", err)
	}
	mgr := newTestManager()
	defer func() { _ = mgr.Close(context.TODO()) }()
	reg := NewRegistry(RegistryDeps{Hub: nil, Manager: mgr, NoSession: true})
	defer reg.Close()

	tool, release, err := reg.borrow(context.Background(), cwd, snapshot, nil, nil)
	if err != nil {
		t.Fatalf("borrow() error = %v", err)
	}
	defer release()

	got, err := tool.Call(context.Background(), json.RawMessage(`{"code":"const hits = await skills_search(\"alpha\"); const body = await skills_read(hits[0].name); return {entry: [hits[0].name, body.includes(\"skill body\")].join(\":\")}","status":"skills"}`))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if !strings.Contains(got, `"entry":"alpha:true"`) {
		t.Fatalf("Call() = %q, want the returned object to carry alpha:true", got)
	}
}
