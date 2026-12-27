package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSkill(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	return path
}

func TestShouldLoadModelVisibleSkillsWhenSkillDirHasFrontMatter(t *testing.T) {
	dir := t.TempDir()
	alphaPath := writeSkill(t, dir, "alpha", "---\nname: alpha\ndescription: Does alpha tasks\n---\n# Alpha\n")
	writeSkill(t, dir, "beta", "---\nname: beta\ndescription: \"Does beta tasks\"\n---\n")

	registry := New()
	registry.Load(dir)

	want := []Skill{
		{Name: "alpha", Description: "Does alpha tasks", Path: alphaPath, ModelInvocation: true},
		{Name: "beta", Description: "Does beta tasks", Path: filepath.Join(dir, "beta", "SKILL.md"), ModelInvocation: true},
	}
	got := registry.Invocable()
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("Invocable() = %#v, want %#v", got, want)
	}
}

func TestShouldSkipDisabledSkillWhenDisableModelInvocationSet(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "alpha", "---\nname: alpha\ndescription: Visible\n---\n")
	writeSkill(t, dir, "hidden", "---\nname: hidden\ndescription: Human only\ndisable-model-invocation: true\n---\n")

	registry := New()
	registry.Load(dir)

	if got := registry.Invocable(); len(got) != 1 || got[0].Name != "alpha" {
		t.Errorf("Invocable() = %#v, want alpha only", got)
	}
	list := registry.List()
	if len(list) != 2 || list[1].Name != "hidden" || list[1].ModelInvocation {
		t.Errorf("List() = %#v, want visible alpha and disabled hidden", list)
	}
	if skill, ok := registry.Lookup("hidden"); !ok || skill.ModelInvocation {
		t.Errorf("Lookup(hidden) = %#v/%v, want disabled skill", skill, ok)
	}
}

func TestShouldUseDirectoryNameWhenFrontMatterNameMissing(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "gamma", "---\ndescription: No name\n---\n")

	registry := New()
	registry.Load(dir)

	got := registry.Invocable()
	if len(got) != 1 || got[0].Name != "gamma" || got[0].Description != "No name" {
		t.Errorf("Invocable() = %#v, want name gamma from directory", got)
	}
}

func TestShouldReplaceEarlierSkillWhenLaterDirHasSameName(t *testing.T) {
	first := t.TempDir()
	second := t.TempDir()
	writeSkill(t, first, "dup", "---\nname: dup\ndescription: First\n---\n")
	secondPath := writeSkill(t, second, "dup", "---\nname: dup\ndescription: Second\n---\n")

	registry := New()
	registry.Load(first, second)

	got := registry.Invocable()
	if len(got) != 1 || got[0].Description != "Second" || got[0].Path != secondPath {
		t.Errorf("Invocable() = %#v, want second dir skill", got)
	}
}

func TestShouldJoinFoldedDescriptionLinesWhenFrontMatterUsesGreaterThan(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "folded", "---\nname: folded\ndescription: >\n  First line\n  second line\n---\n")

	registry := New()
	registry.Load(dir)

	got := registry.Invocable()
	if len(got) != 1 || got[0].Description != "First line second line" {
		t.Errorf("Invocable() = %#v, want folded description", got)
	}
}

func TestShouldCollapseAndCapDescriptionWhenLong(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("a", 600)
	writeSkill(t, dir, "long", "---\nname: long\ndescription: "+long+"\n---\n")

	registry := New()
	registry.Load(dir)

	got := registry.Invocable()
	if len(got) != 1 {
		t.Fatalf("Invocable() = %#v, want one skill", got)
	}
	if len(got[0].Description) != 500 {
		t.Errorf("description length = %d, want 500", len(got[0].Description))
	}
}

func TestShouldIgnoreMissingDirsWhenLoading(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "alpha", "---\nname: alpha\ndescription: A\n---\n")

	registry := New()
	registry.Load(filepath.Join(dir, "missing"), dir)

	if got := registry.Invocable(); len(got) != 1 {
		t.Errorf("Invocable() = %#v, want one skill", got)
	}
}

func TestShouldReturnNearestGitRootWhenInRepository(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}
	cwd := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(cwd, 0o700); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}

	if got := GitRoot(cwd); got != root {
		t.Errorf("GitRoot() = %q, want %q", got, root)
	}
	if got := ProjectRoot(cwd); got != root {
		t.Errorf("ProjectRoot() = %q, want %q", got, root)
	}
}

func TestShouldFallbackToCWDWhenNoGitRoot(t *testing.T) {
	cwd := t.TempDir()

	if got := GitRoot(cwd); got != "" {
		t.Errorf("GitRoot() = %q, want empty", got)
	}
	if got := ProjectRoot(cwd); got != cwd {
		t.Errorf("ProjectRoot() = %q, want %q", got, cwd)
	}
}

func TestShouldListHomeAndProjectSkillDirsWhenCWDGiven(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}
	cwd := filepath.Join(root, "pkg")
	if err := os.MkdirAll(cwd, 0o700); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}
	home := t.TempDir()

	got := Dirs(home, cwd)
	want := []string{
		filepath.Join(home, ".agents", "skills"),
		filepath.Join(home, ".ox", "skills"),
		filepath.Join(root, ".agents", "skills"),
		filepath.Join(root, ".ox", "skills"),
		filepath.Join(cwd, ".agents", "skills"),
		filepath.Join(cwd, ".ox", "skills"),
	}
	if len(got) != len(want) {
		t.Fatalf("Dirs() = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Dirs()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestShouldDeduplicateDirsWhenCWDIsProjectRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}
	home := t.TempDir()

	got := Dirs(home, root)
	want := []string{
		filepath.Join(home, ".agents", "skills"),
		filepath.Join(home, ".ox", "skills"),
		filepath.Join(root, ".agents", "skills"),
		filepath.Join(root, ".ox", "skills"),
	}
	if len(got) != len(want) {
		t.Fatalf("Dirs() = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Dirs()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func skillNames(skills []Skill) []string {
	names := make([]string, len(skills))
	for i := range skills {
		names[i] = skills[i].Name
	}
	return names
}

func TestShouldSearchSkillsByBm25RelevanceWhenQueryProvided(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "cooking", "---\nname: cooking\ndescription: Bake bread\n---\n")
	writeSkill(t, dir, "deploy", "---\nname: deploy\ndescription: Deploy services to kubernetes clusters\n---\n")
	writeSkill(t, dir, "kubernetes", "---\nname: kubernetes\ndescription: Kubernetes helper\n---\n")
	registry := New()
	registry.Load(dir)

	got := registry.Search("kubernetes", 10)
	want := []string{"kubernetes", "deploy"}
	if names := skillNames(got); !equalStrings(names, want) {
		t.Fatalf("Search() = %#v, want names %#v", names, want)
	}
}

func TestShouldSearchSkillsByDescriptionWhenQueryMatchesDescription(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "cooking", "---\nname: cooking\ndescription: Bake bread\n---\n")
	writeSkill(t, dir, "deploy", "---\nname: deploy\ndescription: Deploy services\n---\n")
	registry := New()
	registry.Load(dir)

	got := registry.Search("bread", 10)
	if names := skillNames(got); !equalStrings(names, []string{"cooking"}) {
		t.Fatalf("Search() = %#v, want cooking", names)
	}
}

func TestShouldLimitSkillSearchResultsWhenLimitSet(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "deploy", "---\nname: deploy\ndescription: Deploy services to kubernetes clusters\n---\n")
	writeSkill(t, dir, "kubernetes", "---\nname: kubernetes\ndescription: Kubernetes helper\n---\n")
	registry := New()
	registry.Load(dir)

	got := registry.Search("kubernetes", 1)
	if names := skillNames(got); !equalStrings(names, []string{"kubernetes"}) {
		t.Fatalf("Search(limit=1) = %#v, want kubernetes", names)
	}
}

func TestShouldReturnNilWhenSkillSearchHasNoMatchesOrLimit(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "deploy", "---\nname: deploy\ndescription: Deploy services\n---\n")
	registry := New()
	registry.Load(dir)

	if got := registry.Search("missing", 10); got != nil {
		t.Fatalf("Search(unknown) = %#v, want nil", got)
	}
	if got := registry.Search("", 10); got != nil {
		t.Fatalf("Search(empty) = %#v, want nil", got)
	}
	if got := registry.Search("deploy", 0); got != nil {
		t.Fatalf("Search(limit=0) = %#v, want nil", got)
	}
	if got := registry.Search("deploy", -1); got != nil {
		t.Fatalf("Search(limit=-1) = %#v, want nil", got)
	}
}

func TestShouldReturnNilWhenSkillSearchOnEmptyOrNilRegistry(t *testing.T) {
	empty := New()
	if got := empty.Search("deploy", 10); got != nil {
		t.Fatalf("empty.Search() = %#v, want nil", got)
	}
	var nilRegistry *Registry
	if got := nilRegistry.Search("deploy", 10); got != nil {
		t.Fatalf("nil.Search() = %#v, want nil", got)
	}
}

func TestShouldIncludeDisabledSkillsWhenSearching(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "hidden", "---\nname: hidden\ndescription: Secret deployment runbook\ndisable-model-invocation: true\n---\n")
	registry := New()
	registry.Load(dir)

	got := registry.Search("runbook", 10)
	if names := skillNames(got); !equalStrings(names, []string{"hidden"}) {
		t.Fatalf("Search() = %#v, want hidden", names)
	}
}

func TestShouldRefreshSkillSearchIndexWhenRegistryLoadReplacesSkill(t *testing.T) {
	first := t.TempDir()
	second := t.TempDir()
	writeSkill(t, first, "alpha", "---\nname: alpha\ndescription: Oldword helper\n---\n")
	secondPath := writeSkill(t, second, "alpha", "---\nname: alpha\ndescription: Newword helper\n---\n")
	registry := New()
	registry.Load(first)
	if got := registry.Search("oldword", 10); len(got) != 1 || got[0].Name != "alpha" {
		t.Fatalf("Search(oldword) before reload = %#v, want alpha", got)
	}

	registry.Load(second)
	if got := registry.Search("oldword", 10); got != nil {
		t.Fatalf("Search(oldword) after reload = %#v, want nil", got)
	}
	got := registry.Search("newword", 10)
	if len(got) != 1 || got[0].Path != secondPath {
		t.Fatalf("Search(newword) after reload = %#v, want alpha at %q", got, secondPath)
	}
}

func TestShouldFindSkillByFuzzyQueryWhenBm25Misses(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "teach-me", "---\nname: teach-me\ndescription: explain a concept\n---\n")
	registry := New()
	registry.Load(dir)

	for _, query := range []string{"tchm", "concpt"} {
		got := registry.Search(query, 10)
		if names := skillNames(got); !equalStrings(names, []string{"teach-me"}) {
			t.Fatalf("Search(%q) = %#v, want teach-me via fuzzy", query, names)
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
