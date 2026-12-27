// Package mention lists workspace files for the @mention completion using
// butil's fuzzy matcher and an ignore-aware iterative walk.
package mention

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/bluespada/butil"
)

const (
	// DefaultLimit is how many ranked paths a search returns when the caller
	// asks for none.
	DefaultLimit = 50
	// MaxFolders is how many nested folders a search descends below the
	// directory it walks. A tree nested 64 or 120 folders deep is still
	// traversed.
	MaxFolders = 120
	// MaxFiles bounds how many files one walk collects, keeping a huge tree
	// from being enumerated on every query.
	MaxFiles = 50_000
	// walkerDepth is butil's MaxDepth, which counts the root as depth 1.
	walkerDepth = MaxFolders + 1
)

// File is one matched file path relative to the searched cwd (or absolute for
// an absolute query) with its fuzzy score. Higher scores rank first.
type File struct {
	Path  string
	Score int
}

// Search returns regular files under root whose displayed path fuzzy-matches
// query, best score first, capped at limit. Path prefixes in query let the
// walk leave root: "../shared/file" resolves a sibling directory relative to
// root and "/abs/file" walks an absolute directory, both returned in the form
// the user typed. Ignore files are honored and hidden entries are skipped. A
// query that ends in a path separator ("", "src/", "../") has no fuzzy term:
// it lists folders only, up to dirListDepth levels below the resolved
// directory, so browsing a path never walks its files. A query with a term
// fuzzy-matches files under the resolved directory.
func Search(root, query string, limit int) ([]File, error) {
	if root == "" {
		return nil, nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	root = filepath.Clean(absRoot)
	if limit <= 0 {
		limit = DefaultLimit
	}
	if runtime.GOOS == "windows" {
		query = strings.ReplaceAll(query, "\\", "/")
	}
	absolute := strings.HasPrefix(query, "/")
	searchDir, term := splitQuery(root, query)
	if term == "" {
		return listDirs(root, searchDir, absolute, limit), nil
	}

	files := cachedFiles(searchDir, func() []string {
		return collect(searchDir, inheritedIgnoreRules(searchDir))
	})
	q, err := butil.CompileFuzzy(term, true)
	if err != nil {
		return nil, err
	}
	var matches []File
	for _, full := range files {
		p := displayPath(root, full, absolute)
		score, ok := q.ScoreMatch([]byte(p))
		if !ok {
			continue
		}
		matches = append(matches, File{Path: p, Score: score})
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Score != matches[j].Score {
			return matches[i].Score > matches[j].Score
		}
		return matches[i].Path < matches[j].Path
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches, nil
}

// displayPath renders full relative to root, or absolute when the query was
// absolute, with forward slashes.
func displayPath(root, full string, absolute bool) string {
	if absolute {
		return filepath.ToSlash(full)
	}
	rel, err := filepath.Rel(root, full)
	if err != nil {
		return filepath.ToSlash(full)
	}
	return filepath.ToSlash(rel)
}

// dirListDepth is how many folder levels a query without a fuzzy term shows
// below the directory it resolves, so "@../" offers a few levels of folders
// to pick without walking the files of the tree.
const dirListDepth = 3

// listDirs returns the folders under dir for a query without a fuzzy term, up
// to dirListDepth levels deep. Each path ends in "/" so accepting one opens
// that folder next. Hidden folders and ignored subtrees are pruned.
func listDirs(root, dir string, absolute bool, limit int) []File {
	base := inheritedIgnoreRules(dir)
	var out []File
	var walk func(current string, remaining int, inherited []ignoreRule)
	walk = func(current string, remaining int, inherited []ignoreRule) {
		if remaining <= 0 || len(out) >= limit {
			return
		}
		entries, err := os.ReadDir(current)
		if err != nil {
			return
		}
		rules := append(append([]ignoreRule(nil), inherited...), ignoreRulesIn(current)...)
		for _, entry := range entries {
			if len(out) >= limit {
				return
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || !entry.IsDir() {
				continue
			}
			full := filepath.Join(current, name)
			if ignored(full, true, rules) {
				continue
			}
			out = append(out, File{Path: displayPath(root, full, absolute) + "/"})
			walk(full, remaining-1, rules)
		}
	}
	walk(dir, dirListDepth, base)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// splitQuery splits a query into the directory to walk and the fuzzy term, so
// a path prefix that resolves to a directory narrows the walk and can leave
// root through "../" or an absolute path.
func splitQuery(root, query string) (dir, term string) {
	if query == "." || query == ".." {
		candidate := filepath.Join(root, query)
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return filepath.Clean(candidate), ""
		}
	}
	idx := strings.LastIndex(query, "/")
	if idx < 0 {
		return root, query
	}
	candidate := query[:idx]
	term = query[idx+1:]
	if idx == 0 {
		candidate = "/"
	}
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(root, candidate)
	}
	if info, err := os.Stat(candidate); err == nil && info.IsDir() {
		return filepath.Clean(candidate), term
	}
	return root, query
}

// inheritedIgnoreRules collects ignore files above searchDir down from the
// enclosing repository root, so a narrowed subdirectory keeps its parents'
// rules. The walker reads searchDir's own ignore files.
func inheritedIgnoreRules(searchDir string) []ignoreRule {
	top := searchDir
	for dir := searchDir; ; {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			top = dir
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if top == searchDir {
		return nil
	}
	var dirs []string
	for dir := filepath.Dir(searchDir); ; dir = filepath.Dir(dir) {
		dirs = append(dirs, dir)
		if dir == top {
			break
		}
	}
	var rules []ignoreRule
	for i := len(dirs) - 1; i >= 0; i-- {
		rules = append(rules, ignoreRulesIn(dirs[i])...)
	}
	return rules
}

// collect walks searchDir with butil's parallel walker and returns full paths
// of regular files that pass the ignore rules, capped at MaxFiles. butil calls
// the callback from several workers, so one collector goroutine owns the
// result slice and ignore-file reads are cached in a sync.Map.
func collect(searchDir string, inherited []ignoreRule) []string {
	var ruleCache sync.Map
	loadRules := func(dir string) []ignoreRule {
		if cached, ok := ruleCache.Load(dir); ok {
			return cached.([]ignoreRule)
		}
		rules := ignoreRulesIn(dir)
		actual, _ := ruleCache.LoadOrStore(dir, rules)
		return actual.([]ignoreRule)
	}
	base := append(append([]ignoreRule(nil), inherited...), loadRules(searchDir)...)
	excludes := staticExcludes(base)
	files := make(chan string)
	var out []string
	done := make(chan struct{})
	go func() {
		for file := range files {
			out = append(out, file)
		}
		close(done)
	}()
	var count atomic.Int64
	_ = butil.Walk([]string{searchDir}, butil.WalkOptions{MaxDepth: walkerDepth, ExcludeDir: excludes}, func(entry butil.WalkEntry) {
		if count.Load() >= MaxFiles {
			return
		}
		if ignoredPath(searchDir, entry.Path, base, loadRules) {
			return
		}
		if count.Add(1) > MaxFiles {
			return
		}
		files <- entry.Path
	})
	close(files)
	<-done
	return out
}

// ignoredPath applies the inherited rules and the ignore files found in each
// directory between searchDir and full, in order. It also checks each ancestor
// directory so a directory-only rule prunes every file under it.
func ignoredPath(searchDir, full string, base []ignoreRule, rulesFor func(string) []ignoreRule) bool {
	active := base
	dir := searchDir
	if rel, err := filepath.Rel(searchDir, full); err == nil {
		parts := strings.Split(rel, string(filepath.Separator))
		for _, part := range parts[:max(len(parts)-1, 0)] {
			dir = filepath.Join(dir, part)
			if ignored(dir, true, active) {
				return true
			}
			active = append(append([]ignoreRule(nil), active...), rulesFor(dir)...)
		}
	}
	return ignored(full, false, active)
}

// staticExcludes reports literal directory names from the rules that butil's
// walker can prune before entering them.
func staticExcludes(rules []ignoreRule) []string {
	seen := make(map[string]bool)
	var out []string
	for _, rule := range rules {
		if rule.negated || rule.anchored || rule.pattern == "" || strings.ContainsAny(rule.pattern, "*?[") {
			continue
		}
		if !seen[rule.pattern] {
			seen[rule.pattern] = true
			out = append(out, rule.pattern)
		}
	}
	return out
}
