package mention

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestShouldFuzzyMatchRelativePathsIgnoringCase(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "docs", "README.md"), "readme")
	writeFile(t, filepath.Join(root, "cmd", "server", "main.go"), "main")

	files, err := Search(root, "rdme", 10)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(files) != 1 || files[0].Path != "docs/README.md" {
		t.Fatalf("Search(rdme) = %+v, want docs/README.md", files)
	}
}

func TestShouldFindFilesInFoldersAt120Depth(t *testing.T) {
	root := t.TempDir()
	parts := make([]string, 120)
	for i := range parts {
		parts[i] = "d" + strconv.Itoa(i)
	}
	rel := strings.Join(append(parts, "target.go"), "/")
	writeFile(t, filepath.Join(root, filepath.FromSlash(rel)), "package deep")

	files, err := Search(root, "target", 10)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(files) != 1 || files[0].Path != rel {
		t.Fatalf("Search(target) = %+v, want the 120-deep file", files)
	}
}

func TestShouldHonorGitignoreAndOtherIgnoreFiles(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".gitignore"), "ignored.log\nbuild/\nexact/file.go\n!keep.log\n")
	writeFile(t, filepath.Join(root, ".aiignore"), "secret.txt\n")
	writeFile(t, filepath.Join(root, "ignored.log"), "x")
	writeFile(t, filepath.Join(root, "keep.log"), "x")
	writeFile(t, filepath.Join(root, "build", "out.txt"), "x")
	writeFile(t, filepath.Join(root, "exact", "file.go"), "x")
	writeFile(t, filepath.Join(root, "secret.txt"), "x")
	writeFile(t, filepath.Join(root, "src", "main.go"), "x")
	writeFile(t, filepath.Join(root, "src", ".gitignore"), "nested.txt\n")
	writeFile(t, filepath.Join(root, "src", "nested.txt"), "x")

	files, err := Search(root, "", 20)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	var got []string
	for _, file := range files {
		if strings.HasSuffix(file.Path, "/") {
			got = append(got, file.Path)
		}
	}
	want := []string{"exact/", "src/"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("Search(empty) = %v, want the folders %v", got, want)
	}
}

func TestShouldListFoldersOnlyUpToThreeLevelsDeep(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "project")
	sibling := filepath.Join(base, "shared")
	writeFile(t, filepath.Join(root, "pkg", "app.go"), "x")
	writeFile(t, filepath.Join(sibling, "top.go"), "x")
	writeFile(t, filepath.Join(sibling, "sub", "deep", "deeper", "leaf.go"), "x")
	writeFile(t, filepath.Join(sibling, "folder", "inner.txt"), "x")

	shared, err := Search(root, "../shared/", 10)
	if err != nil {
		t.Fatalf("Search(../shared/) error = %v", err)
	}
	want := []string{"../shared/folder/", "../shared/sub/", "../shared/sub/deep/", "../shared/sub/deep/deeper/"}
	var gotShared []string
	for _, f := range shared {
		if strings.HasSuffix(f.Path, "/") {
			gotShared = append(gotShared, f.Path)
		}
	}
	if len(gotShared) != len(want) {
		t.Fatalf("Search(../shared/) folders = %+v, want %v", gotShared, want)
	}
	for i := range want {
		if gotShared[i] != want[i] {
			t.Fatalf("Search(../shared/) folders = %+v, want %v", gotShared, want)
		}
	}

	parent, err := Search(root, "../", 10)
	if err != nil {
		t.Fatalf("Search(../) error = %v", err)
	}
	want = []string{"./", "../shared/", "pkg/", "../shared/folder/", "../shared/sub/", "../shared/sub/deep/"}
	var gotParent []string
	for _, f := range parent {
		if strings.HasSuffix(f.Path, "/") {
			gotParent = append(gotParent, f.Path)
		}
	}
	if len(gotParent) != len(want) {
		t.Fatalf("Search(../) folders = %+v, want the folders %v", gotParent, want)
	}
	for i := range want {
		if gotParent[i] != want[i] {
			t.Fatalf("Search(../) folders = %+v, want the folders %v", gotParent, want)
		}
	}

	own, err := Search(root, "", 10)
	if err != nil {
		t.Fatalf("Search(empty) error = %v", err)
	}
	if len(own) != 2 || own[0].Path != "pkg/" || own[1].Path != "pkg/app.go" {
		t.Fatalf("Search(empty) = %+v, want pkg/, pkg/app.go", own)
	}
}

func TestShouldWalkOutsideTheWorkingDirectory(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "project")
	sibling := filepath.Join(base, "shared")
	writeFile(t, filepath.Join(root, "main.go"), "x")
	writeFile(t, filepath.Join(sibling, "target.go"), "x")

	relative, err := Search(root, "../shared/tar", 10)
	if err != nil {
		t.Fatalf("Search(relative) error = %v", err)
	}
	if len(relative) != 1 || relative[0].Path != "../shared/target.go" {
		t.Fatalf("Search(../shared/tar) = %+v, want ../shared/target.go", relative)
	}

	absolute, err := Search(root, filepath.ToSlash(sibling)+"/tar", 10)
	if err != nil {
		t.Fatalf("Search(absolute) error = %v", err)
	}
	if len(absolute) != 1 || absolute[0].Path != filepath.ToSlash(filepath.Join(sibling, "target.go")) {
		t.Fatalf("Search(abs) = %+v, want the absolute sibling path", absolute)
	}
}

func TestShouldReuseTheCachedWalkAcrossQueries(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "alpha.go"), "x")
	if _, err := Search(root, "alpha", 5); err != nil {
		t.Fatalf("Search(alpha) error = %v", err)
	}
	writeFile(t, filepath.Join(root, "beta.go"), "x")
	if got, err := Search(root, "beta", 5); err != nil || len(got) != 0 {
		t.Fatalf("Search(beta) = %+v, %v; want the cached walk without beta", got, err)
	}
	resetTreeCache()
	if got, err := Search(root, "beta", 5); err != nil || len(got) != 1 || got[0].Path != "beta.go" {
		t.Fatalf("Search(beta) after reset = %+v, %v; want beta.go", got, err)
	}
}

func TestShouldListLexicallyFirstFoldersForAnEmptyQuery(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "z", "f.txt"), "z")
	writeFile(t, filepath.Join(root, "a", "f.txt"), "a")
	writeFile(t, filepath.Join(root, "m", "f.txt"), "m")

	files, err := Search(root, "", 2)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	var got []string
	for _, f := range files {
		if strings.HasSuffix(f.Path, "/") {
			got = append(got, f.Path)
		}
	}
	if len(got) != 2 || got[0] != "a/" || got[1] != "m/" {
		t.Fatalf("Search(empty) folders = %+v, want the first two lexical folders", got)
	}
}
func TestShouldListFoldersBeforeFilesForADirectoryQuery(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "alpha", "inner.txt"), "x")
	writeFile(t, filepath.Join(root, "alpha.txt"), "x")
	writeFile(t, filepath.Join(root, "beta.txt"), "x")

	got, err := Search(root, "", 10)
	if err != nil {
		t.Fatalf("Search(empty) error = %v", err)
	}
	want := []string{"alpha/", "alpha.txt", "beta.txt", "alpha/inner.txt"}
	if len(got) != len(want) {
		t.Fatalf("Search(empty) = %+v, want %v", got, want)
	}
	for i := range want {
		if got[i].Path != want[i] {
			t.Fatalf("Search(empty) = %+v, want %v", got, want)
		}
	}
}

func TestShouldFuzzyMatchFoldersAheadOfFiles(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "src", "main.go"), "x")
	writeFile(t, filepath.Join(root, "src.go"), "x")
	writeFile(t, filepath.Join(root, "other.txt"), "x")
	resetTreeCache()

	got, err := Search(root, "src", 10)
	if err != nil {
		t.Fatalf("Search(src) error = %v", err)
	}
	if len(got) != 3 || got[0].Path != "src/" || got[1].Path != "src.go" || got[2].Path != "src/main.go" {
		t.Fatalf("Search(src) = %+v, want src/, src.go, src/main.go", got)
	}
}

func TestShouldNotWalkDeeperOnceShallowBandFillsLimit(t *testing.T) {
	root := t.TempDir()
	for i := range 5 {
		writeFile(t, filepath.Join(root, "deep", "a", "b", "c", "d", "e", "f", "match-"+strconv.Itoa(i)+".go"), "x")
	}
	writeFile(t, filepath.Join(root, "top-match.go"), "x")
	resetTreeCache()

	got, err := Search(root, "match", 1)
	if err != nil {
		t.Fatalf("Search(match) error = %v", err)
	}
	if len(got) != 1 || got[0].Path != "top-match.go" {
		t.Fatalf("Search(match, 1) = %+v, want the shallow match", got)
	}
}

func TestShouldFindAMatchOnlyInADeeperBand(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a", "b", "c", "d", "e", "deep-only.go"), "x")
	resetTreeCache()

	got, err := Search(root, "deeponly", 10)
	if err != nil {
		t.Fatalf("Search(deeponly) error = %v", err)
	}
	if len(got) != 1 || got[0].Path != "a/b/c/d/e/deep-only.go" {
		t.Fatalf("Search(deeponly) = %+v, want the deep match", got)
	}
}

func TestShouldRankSiblingPathAboveDeepSubsequenceMatches(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "project")
	writeFile(t, filepath.Join(root, "main.go"), "x")
	writeFile(t, filepath.Join(base, "butil", "README.md"), "x")
	for i := range 60 {
		writeFile(t, filepath.Join(base, "codex", "a", "b", "c", "d", "async-utils-"+strconv.Itoa(i)+".go"), "x")
	}
	resetTreeCache()

	got, err := Search(root, "../util", 10)
	if err != nil {
		t.Fatalf("Search(../util) error = %v", err)
	}
	if len(got) == 0 || got[0].Path != "../butil/" {
		t.Fatalf("Search(../util) = %+v, want ../butil/ first", got)
	}
}
