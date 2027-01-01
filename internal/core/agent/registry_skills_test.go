package agent

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/bluespada/ox/internal/core/skills"
	"github.com/bluespada/ox/internal/core/system_prompt"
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
	rt := newTestManager()
	defer func() { _ = rt.Close(context.TODO()) }()
	pool := newTestRegistryPool(ctx, hub, rt, &RegistryDeps{})
	defer pool.Close()
	ref, err := pool.NewAgent(ctx, "", "", cwd, false, false)
	if err != nil {
		t.Fatalf("NewAgent() error = %v", err)
	}
	_ = waitForSnapshot(t, pool.agents[ref.SessionID])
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

func TestShouldWaitForTheSnapshotWhenSkillsAreAskedBeforeItLands(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	svc := &agentService{session: "s1", ready: make(chan struct{}), cancel: cancel, service: NewService(ctx, ServiceOptions{})}
	defer svc.Close()
	reg := NewRegistry(RegistryDeps{NoSession: true})
	t.Cleanup(reg.Close)
	reg.agents["s1"] = svc

	go func() {
		time.Sleep(20 * time.Millisecond)
		svc.prompts.Store(&system_prompt.Snapshot{
			Skills: []skills.Skill{{Name: "alpha", Description: "alpha skill", ModelInvocation: true}},
		})
		svc.markReady()
	}()
	got, err := reg.Skills(context.Background(), "s1")
	if err != nil {
		t.Fatalf("Skills() error = %v", err)
	}
	if len(got) != 1 || got[0].Name != "alpha" || got[0].Description != "alpha skill" {
		t.Fatalf("Skills() = %+v, want alpha after waiting for the snapshot", got)
	}
}

func TestShouldReturnNilSkillsWhenTheSnapshotIsEmpty(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	svc := &agentService{session: "s2", ready: make(chan struct{}), cancel: cancel, service: NewService(ctx, ServiceOptions{})}
	defer svc.Close()
	svc.markReady()
	reg := NewRegistry(RegistryDeps{NoSession: true})
	t.Cleanup(reg.Close)
	reg.agents["s2"] = svc

	got, err := reg.Skills(context.Background(), "s2")
	if err != nil {
		t.Fatalf("Skills() error = %v", err)
	}
	if got != nil {
		t.Fatalf("Skills() = %+v, want nil for a snapshot with no skills", got)
	}
}
