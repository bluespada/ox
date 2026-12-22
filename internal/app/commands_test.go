package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShouldListInvocableSkillsWhenScreenSourcesBuilt(t *testing.T) {
	env := setupConfig(t, "{}", "")
	writePromptFile(t, filepath.Join(env.cwd, ".ox", "skills", "alpha", "SKILL.md"),
		"---\nname: alpha\ndescription: Alpha skill\n---\n")
	writePromptFile(t, filepath.Join(env.cwd, ".ox", "skills", "hidden", "SKILL.md"),
		"---\nname: hidden\ndescription: Hidden skill\ndisable-model-invocation: true\n---\n")
	a := &App{opts: Options{}, cwd: env.cwd, home: env.home}

	sources := a.screenSources()

	if len(sources.Skills) != 1 {
		t.Fatalf("skills = %+v, want only alpha", sources.Skills)
	}
	if sources.Skills[0].Value != "alpha" || sources.Skills[0].Label != "$alpha" {
		t.Fatalf("skill = %+v, want value alpha with label $alpha", sources.Skills[0])
	}
	if len(sources.Commands) == 0 {
		t.Fatal("commands = none, want the slash commands")
	}
	if sources.Files == nil {
		t.Fatal("Files = nil, want a workspace file lister")
	}
}

func TestShouldCompleteWorkspaceFilesWhenScreenSourcesBuilt(t *testing.T) {
	env := setupConfig(t, "{}", "")
	if err := os.WriteFile(filepath.Join(env.cwd, "notes.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &App{opts: Options{}, cwd: env.cwd, home: env.home}

	items := a.screenSources().Files("no")

	if len(items) != 1 || items[0].Value != "notes.md" {
		t.Fatalf("files = %+v, want notes.md", items)
	}
}
