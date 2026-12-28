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

// Search returns regular files and folders under root whose displayed path
// fuzzy-matches query, folders ahead of files at equal score, capped at limit.
// Path prefixes in query let the walk leave root: "../shared/file" resolves a
// sibling directory relative to root and "/abs/file" walks an absolute
// directory, both returned in the form the user typed. Ignore files are
// honored and hidden entries are skipped. A query that ends in a path
// separator ("", "src/", "../") has no fuzzy term: it lists folders first,
// then files at each level up to dirListDepth levels below the resolved
// directory, so browsing a path never walks the whole tree. A query with a
// term fuzzy-matches files and folders under the resolved directory.

const (
	// folderBonus ranks a folder ahead of a file with the same fuzzy score.
	folderBonus = 8
	// segmentBonus rewards a path segment containing the query.
	segmentBonus = 6
	// prefixBonus favors paths under the "../" chain the user typed.
	prefixBonus = 24
	// depthPenalty discounts deep matches so shallow sibling paths win.
	depthPenalty = 8
)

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

	entries := cachedTreeEntries(searchDir, func() []treeEntry {
		return collect(searchDir, inheritedIgnoreRules(searchDir))
	})
	q, err := butil.CompileFuzzy(term, true)
	if err != nil {
		return nil, err
	}
	prefix := searchDirPrefix(query)
	var matches []File
	for _, entry := range entries {
		p := displayPath(root, entry.path, absolute)
		score, ok := q.ScoreMatch([]byte(p))
		if !ok {
			continue
		}
		score = rankScore(score, p, term, prefix, entry.dir)
		if entry.dir {
			p += "/"
		}
		matches = append(matches, File{Path: p, Score: score})
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Score != matches[j].Score {
			return matches[i].Score > matches[j].Score
		}
		di := strings.HasSuffix(matches[i].Path, "/")
		dj := strings.HasSuffix(matches[j].Path, "/")
		if di != dj {
			return di
		}
		return matches[i].Path < matches[j].Path
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches, nil
}

// rankScore refines butil's greedy fuzzy score with path locality signals so
// shallow paths matching the typed directory prefix outrank deep incidental
// subsequence hits.
func rankScore(score int, p, term, prefix string, dir bool) int {
	if dir {
		score += folderBonus
	}
	if prefix != "" && strings.HasPrefix(p, prefix) {
		score += prefixBonus
	}
	folded := strings.ToLower(term)
	for _, seg := range strings.Split(strings.TrimSuffix(p, "/"), "/") {
		if strings.Contains(strings.ToLower(seg), folded) {
			score += segmentBonus
			break
		}
	}
	score -= depthPenalty * strings.Count(p, "/")
	score -= len(p) / 8
	return score
}

// searchDirPrefix returns the leading "../" chain in query.
func searchDirPrefix(query string) string {
	var prefix string
	for strings.HasPrefix(query, "../") {
		prefix += "../"
		query = query[3:]
	}
	return prefix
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

// listDirs returns folders and files under dir for a query without a fuzzy
// term, up to dirListDepth levels deep. Folders come first at each level and
// end in "/" so accepting one opens that folder next. Hidden entries and
// ignored subtrees are pruned.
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
		for _, pass := range []bool{true, false} {
			for _, entry := range entries {
				if len(out) >= limit {
					return
				}
				name := entry.Name()
				if strings.HasPrefix(name, ".") || entry.IsDir() != pass {
					continue
				}
				full := filepath.Join(current, name)
				if ignored(full, pass, rules) {
					continue
				}
				p := displayPath(root, full, absolute)
				if pass {
					p += "/"
				}
				out = append(out, File{Path: p})
			}
		}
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
			walk(full, remaining-1, rules)
		}
	}
	walk(dir, dirListDepth, base)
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

// treeEntry is one regular file or folder in a cached walk. Folder paths end
// in a separator.
type treeEntry struct {
	path string
	dir  bool
}

// collect walks searchDir with butil's parallel walker and returns regular
// files plus their parent folders, capped at MaxFiles. butil reports files only
// and calls the callback from several workers, so one collector goroutine owns
// the result slice, derives folder entries from the reported paths, and caches
// ignore-file reads in a sync.Map. Empty folders appear in directory listings
// but not in fuzzy results.
func collect(searchDir string, inherited []ignoreRule) []treeEntry {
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
	entries := make(chan treeEntry)
	var out []treeEntry
	done := make(chan struct{})
	seenDirs := make(map[string]bool)
	go func() {
		for entry := range entries {
			out = append(out, entry)
			for dir := filepath.Dir(entry.path); dir != searchDir && dir != "." && dir != string(filepath.Separator); dir = filepath.Dir(dir) {
				if seenDirs[dir] {
					continue
				}
				seenDirs[dir] = true
				out = append(out, treeEntry{path: dir + string(filepath.Separator), dir: true})
			}
		}
		close(done)
	}()
	var count atomic.Int64
	_ = butil.Walk([]string{searchDir}, butil.WalkOptions{MaxDepth: walkerDepth, ExcludeDir: excludes}, func(entry butil.WalkEntry) {
		if count.Load() >= MaxFiles {
			return
		}
		if ignoredPath(searchDir, entry.Path, entry.IsDir, base, loadRules) {
			return
		}
		if count.Add(1) > MaxFiles {
			return
		}
		entries <- treeEntry{path: entry.Path}
	})
	close(entries)
	<-done
	return out
}

// ignoredPath applies the inherited rules and the ignore files found in each
// directory between searchDir and full, in order. It also checks each ancestor
// directory so a directory-only rule prunes every file under it.
func ignoredPath(searchDir, full string, isDir bool, base []ignoreRule, rulesFor func(string) []ignoreRule) bool {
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
	return ignored(full, isDir, active)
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
