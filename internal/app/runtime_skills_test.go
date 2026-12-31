package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestShouldExposeSkillsFunctionsThroughRuntimeBorrow(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	writePromptFile(t, filepath.Join(cwd, ".agents", "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: alpha skill\n---\nskill body")

	snapshot, err := buildPromptSnapshot(home, cwd)
	if err != nil {
		t.Fatalf("buildPromptSnapshot() error = %v", err)
	}
	rt := newRuntimeService()
	defer rt.shutdown()

	tool, release, err := rt.borrow(cwd, snapshot.registry, context.Background(), nil, nil)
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
