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
	// from being enumerated on every query. A typical query stops at a shallow
	// depth band long before reaching it.
	MaxFiles = 5_000
	// walkerDepth is butil's MaxDepth, which counts the root as depth 1.
	walkerDepth = MaxFolders + 1
)

// depthBands are the walk depths a fuzzy search tries in order, in butil
// MaxDepth units (the searched directory is depth 1). A band that fills the
// result limit ends the search, so a typical query never walks past the first
// few folders; the full depth is only reached when the shallow bands find
// almost nothing.
var depthBands = []int{4, 5, 6, walkerDepth}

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
// term fuzzy-matches files and folders under the resolved directory, walking
// depthBands one band at a time and stopping as soon as a band fills limit.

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

	q, err := butil.CompileFuzzy(term, true)
	if err != nil {
		return nil, err
	}
	prefix := searchDirPrefix(query)
	foldedTerm := strings.ToLower(term)
	inherited := inheritedIgnoreRules(searchDir)
	// Try a shallow walk first and descend one band at a time. A query that
	// fills the limit at a shallow depth returns without ever walking the
	// whole tree; only a query with few matches pays for the deep bands.
	var matches []File
	for i, depth := range depthBands {
		entries, _ := cachedTreeEntries(searchDir, depth, func(depth int) []treeEntry {
			return collectAt(searchDir, inherited, depth)
		})
		matches = matches[:0]
		for _, entry := range entries {
			p := displayPath(root, entry.path, absolute)
			score, ok := q.ScoreMatch([]byte(p))
			if !ok {
				continue
			}
			score = rankScore(score, p, foldedTerm, prefix, entry.dir)
			if entry.dir {
				p += "/"
			}
			matches = append(matches, File{Path: p, Score: score})
		}
		if len(matches) >= limit || i == len(depthBands)-1 {
			break
		}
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
func rankScore(score int, p, foldedTerm, prefix string, dir bool) int {
	if dir {
		score += folderBonus
	}
	if prefix != "" && strings.HasPrefix(p, prefix) {
		score += prefixBonus
	}
	if hasSegment(p, foldedTerm) {
		score += segmentBonus
	}
	score -= depthPenalty * strings.Count(p, "/")
	score -= len(p) / 8
	return score
}

// hasSegment reports whether any slash-separated segment of p contains term,
// ignoring ASCII case. It scans p in place, so scoring allocates nothing.
func hasSegment(p, term string) bool {
	for len(p) > 0 {
		seg := p
		if i := strings.IndexByte(p, '/'); i >= 0 {
			seg, p = p[:i], p[i+1:]
		} else {
			p = ""
		}
		if seg == "" {
			continue
		}
		if containsFold(seg, term) {
			return true
		}
	}
	return false
}

func containsFold(s, lowerTerm string) bool {
	if len(lowerTerm) == 0 {
		return true
	}
	for i := 0; i+len(lowerTerm) <= len(s); i++ {
		if lowerASCII(s[i]) != lowerTerm[0] {
			continue
		}
		match := true
		for j := 1; j < len(lowerTerm); j++ {
			if lowerASCII(s[i+j]) != lowerTerm[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func lowerASCII(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 32
	}
	return c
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
	if rel, ok := relUnder(root, full); ok {
		return strings.TrimSuffix(rel, string(filepath.Separator))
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
	return collectAt(searchDir, inherited, walkerDepth)
}

func collectAt(searchDir string, inherited []ignoreRule, maxDepth int) []treeEntry {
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
	// prune is the per-directory ignore state of the walk: the rules that
	// apply inside the directory and whether the directory itself is ignored.
	// Resolving it once per directory keeps a file test to one lookup instead
	// of rebuilding the rule slice for every ancestor of every file.
	var prune sync.Map // map[string]dirState
	var pruneFor func(dir string) dirState
	pruneFor = func(dir string) dirState {
		if cached, ok := prune.Load(dir); ok {
			return cached.(dirState)
		}
		state := dirState{rules: base}
		if dir != searchDir {
			parent := pruneFor(filepath.Dir(dir))
			state.ignored = parent.ignored || ignored(dir, true, parent.rules)
			if rules := loadRules(dir); len(rules) > 0 {
				state.rules = append(append([]ignoreRule(nil), parent.rules...), rules...)
			} else {
				state.rules = parent.rules
			}
		}
		prune.Store(dir, state)
		return state
	}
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
	stop := new(atomic.Bool)
	_ = butil.Walk([]string{searchDir}, butil.WalkOptions{MaxDepth: maxDepth, ExcludeDir: excludes}, func(entry butil.WalkEntry) {
		if stop.Load() {
			return
		}
		if count.Load() >= MaxFiles {
			stop.Store(true)
			return
		}
		if ignoredPath(searchDir, entry.Path, entry.IsDir, base, pruneFor) {
			return
		}
		if count.Add(1) > MaxFiles {
			stop.Store(true)
			return
		}
		entries <- treeEntry{path: entry.Path}
	})
	close(entries)
	<-done
	return out
}

// dirState is the ignore state inside one directory: the rules that apply
// there and whether it or one of its ancestors is ignored.
type dirState struct {
	rules   []ignoreRule
	ignored bool
}

// ignoredPath applies the rules of the directory holding full and reports
// whether an ancestor directory is already ignored.
func ignoredPath(searchDir, full string, isDir bool, base []ignoreRule, pruneFor func(string) dirState) bool {
	if dir, ok := relUnder(searchDir, full); ok {
		parent := pruneFor(searchDir + "/" + strings.TrimSuffix(dir, "/"))
		if parent.ignored {
			return true
		}
		return ignored(full, isDir, parent.rules)
	}
	return ignored(full, isDir, base)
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
