package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/bluespada/ox/internal/transport"
)

func TestShouldListInvocableSkillsFromTheAgentSnapshot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ctx := context.Background()
	cwd := t.TempDir()
	writePromptFile(t, filepath.Join(cwd, ".agents", "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: alpha skill\n---\nbody")
	writePromptFile(t, filepath.Join(cwd, ".agents", "skills", "hidden", "SKILL.md"),
		"---\nname: hidden\ndescription: hidden skill\ndisable-model-invocation: true\n---\nbody")

	hub := transport.New()
	defer hub.Close()
	rt := newRuntimeService()
	defer rt.shutdown()
	pool := newAgentPool(ctx, hub, rt, &Options{})
	defer pool.Close()
	ref, err := pool.NewAgent(ctx, "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	skills, err := pool.Skills(ctx, ref.SessionID)
	if err != nil {
		t.Fatalf("Skills() error = %v", err)
	}
	if len(skills) != 1 || skills[0].Name != "alpha" || skills[0].Description != "alpha skill" {
		t.Fatalf("Skills() = %+v, want only the invocable alpha skill", skills)
	}
	if _, err := pool.Skills(ctx, "missing"); err == nil {
		t.Fatal("Skills(missing) error = nil, want unknown agent")
	}
}
