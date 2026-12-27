package mention

import (
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ignoreNames are the ignore files read in every directory, in order. A rule
// in a later file overrides an earlier one; rules in a nested directory
// override its parents.
var ignoreNames = []string{".gitignore", ".ignore", ".aiignore", ".rgignore"}

// ignoreRule is one pattern read from an ignore file based at base.
type ignoreRule struct {
	base     string
	pattern  string
	negated  bool
	dirOnly  bool
	anchored bool
}

// ignoreRulesIn reads the ignore files directly under dir and the repository's
// .git/info/exclude when dir is a repository root.
func ignoreRulesIn(dir string) []ignoreRule {
	var rules []ignoreRule
	for _, name := range ignoreNames {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		rules = append(rules, parseIgnore(dir, string(data))...)
	}
	if data, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude")); err == nil {
		rules = append(rules, parseIgnore(dir, string(data))...)
	}
	return rules
}

// parseIgnore turns one ignore file into ordered rules. It understands
// comments, negation, trailing-slash directory patterns, anchored patterns,
// and * ? [] ** globs.
func parseIgnore(base, text string) []ignoreRule {
	var rules []ignoreRule
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		negated := strings.HasPrefix(line, "!")
		if negated {
			line = line[1:]
		}
		dirOnly := strings.HasSuffix(line, "/")
		if dirOnly {
			line = strings.TrimSuffix(line, "/")
		}
		anchored := strings.HasPrefix(line, "/") || strings.Contains(line, "/")
		line = strings.TrimPrefix(line, "/")
		if line == "" {
			continue
		}
		rules = append(rules, ignoreRule{
			base:     base,
			pattern:  line,
			negated:  negated,
			dirOnly:  dirOnly,
			anchored: anchored,
		})
	}
	return rules
}

// ignored reports whether full is ignored by the ordered rules, where the last
// matching rule wins. Paths outside a rule's base never match it.
func ignored(full string, isDir bool, rules []ignoreRule) bool {
	ignored := false
	for _, rule := range rules {
		if rule.dirOnly && !isDir {
			continue
		}
		if rule.matches(full) {
			ignored = !rule.negated
		}
	}
	return ignored
}

func (r ignoreRule) matches(full string) bool {
	rel, err := filepath.Rel(r.base, full)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	rel = filepath.ToSlash(rel)
	if !r.anchored {
		ok, _ := path.Match(r.pattern, path.Base(rel))
		return ok
	}
	return matchSegments(strings.Split(r.pattern, "/"), strings.Split(rel, "/"))
}

// matchSegments matches a slash-separated glob where ** spans any number of
// path segments.
func matchSegments(pattern, name []string) bool {
	if len(pattern) == 0 {
		return len(name) == 0
	}
	if pattern[0] == "**" {
		if matchSegments(pattern[1:], name) {
			return true
		}
		return len(name) > 0 && matchSegments(pattern, name[1:])
	}
	if len(name) == 0 {
		return false
	}
	ok, err := path.Match(pattern[0], name[0])
	if err != nil || !ok {
		return false
	}
	return matchSegments(pattern[1:], name[1:])
}
