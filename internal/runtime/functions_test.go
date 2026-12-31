package runtime

import (
	"testing"

	"github.com/bluespada/ox/internal/core/skills"
)

func TestShouldBuildDefaultFunctionsWithSkillsWhenRegistryPresent(t *testing.T) {
	registry := skills.New()
	fns := DefaultFunctions("/tmp/project", registry)
	if len(fns) == 0 {
		t.Fatal("functions empty, want built-in tool catalog")
	}
	found := false
	for _, fn := range fns {
		switch fn.Definition().Name {
		case "shell", "read", "write", "edit", "skills_search", "skills_read":
			found = true
		}
	}
	if !found {
		t.Fatalf("functions = %d entries, want shell/read/write/edit/skills entries", len(fns))
	}
}

func TestShouldBuildDefaultFunctionsWithoutSkillsWhenRegistryNil(t *testing.T) {
	withSkills := DefaultFunctions("/tmp/project", skills.New())
	withoutSkills := DefaultFunctions("/tmp/project", nil)
	if len(withoutSkills) >= len(withSkills) {
		t.Fatalf("without skills = %d functions, want fewer than with skills = %d", len(withoutSkills), len(withSkills))
	}
	if len(withoutSkills) == 0 {
		t.Fatal("functions empty without skills, want built-in catalog minus skills")
	}
}
